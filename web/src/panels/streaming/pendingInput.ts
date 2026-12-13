import { computed, onScopeDispose, ref, watch, type Ref } from "vue";
import { ChannelStatus } from "@/stores/streamChannels";

// Enough for a typed command or a short paste.
export const PENDING_INPUT_LIMIT = 4096;
export const PENDING_INPUT_RETRY_MS = 50;
// The server caps one stream message (4 MiB by default), so a large paste goes
// out in pieces. 256 Ki UTF-16 units stay under 1 MiB of UTF-8.
export const INPUT_CHUNK = 256 * 1024;

// splitInput cuts data into INPUT_CHUNK pieces without splitting a surrogate
// pair, and without starting a piece with NUL, which marks a control message.
export function splitInput(data: string, size = INPUT_CHUNK): string[] {
  const parts: string[] = [];
  let start = 0;
  while (data.length - start > size) {
    let end = start + size;
    while (end > start + 1) {
      const code = data.charCodeAt(end);
      const lowSurrogate = code >= 0xdc00 && code <= 0xdfff;
      if (!lowSurrogate && data[end] !== "\0") break;
      end--;
    }
    parts.push(data.slice(start, end));
    start = end;
  }
  parts.push(data.slice(start));
  return parts;
}

export interface PendingInputOptions {
  limit?: number;
  onDiscard?: () => void;
}

// Holds keystrokes typed while a stream is still connecting and flushes them,
// in order, once it opens. The shell gets all of it or none of it: overflowing
// the limit discards the queue and refuses further input until the stream
// opens, so a dropped paste can never splice the keystrokes around it into
// one command. Input is also discarded if the stream fails or closes.
export function usePendingInput(
  status: Readonly<Ref<ChannelStatus>>,
  send: (data: string) => boolean,
  options: PendingInputOptions = {},
) {
  const limit = options.limit ?? PENDING_INPUT_LIMIT;
  const queue: string[] = [];
  const queued = ref(0);
  const discarding = ref(false);
  let retry: ReturnType<typeof setTimeout> | undefined;

  function cancelRetry(): void {
    if (retry) clearTimeout(retry);
    retry = undefined;
  }

  function clear(): void {
    cancelRetry();
    queue.length = 0;
    queued.value = 0;
  }

  function flush(): void {
    cancelRetry();
    while (queue.length && status.value === ChannelStatus.Open) {
      if (!send(queue[0])) {
        retry = setTimeout(flush, PENDING_INPUT_RETRY_MS);
        return;
      }
      queued.value -= queue.shift()!.length;
    }
  }

  function discard(): void {
    clear();
    discarding.value = true;
    options.onDiscard?.();
  }

  function enqueue(parts: string[]): void {
    for (const part of parts) {
      queue.push(part);
      queued.value += part.length;
    }
    flush();
  }

  function write(data: string): void {
    if (discarding.value) return;
    const state = status.value;
    if (state !== ChannelStatus.Connecting && state !== ChannelStatus.Open) {
      return;
    }
    const parts = splitInput(data);
    if (state === ChannelStatus.Open && !queue.length) {
      let sent = 0;
      while (sent < parts.length && send(parts[sent])) sent++;
      if (sent === parts.length) return;
      // Part of a paste is already out; the rest must follow, whatever its
      // size, or the shell would run a truncated paste.
      if (sent > 0) {
        enqueue(parts.slice(sent));
        return;
      }
    }
    if (queued.value + data.length > limit) {
      discard();
      return;
    }
    enqueue(parts);
  }

  watch(
    status,
    (next) => {
      if (next === ChannelStatus.Open) {
        discarding.value = false;
        flush();
      } else if (next !== ChannelStatus.Connecting) {
        discarding.value = false;
        clear();
      }
    },
    { flush: "sync" },
  );

  onScopeDispose(cancelRetry);

  return {
    write,
    clear,
    discarding: computed(() => discarding.value),
    pending: computed(() => queued.value > 0),
  };
}
