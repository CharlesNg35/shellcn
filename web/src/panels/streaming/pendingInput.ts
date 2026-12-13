import { computed, onScopeDispose, ref, watch, type Ref } from "vue";
import { ChannelStatus } from "@/stores/streamChannels";

// Enough for a typed command or a short paste.
export const PENDING_INPUT_LIMIT = 4096;
export const PENDING_INPUT_RETRY_MS = 50;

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

  function write(data: string): void {
    if (discarding.value) return;
    const state = status.value;
    if (state !== ChannelStatus.Connecting && state !== ChannelStatus.Open) {
      return;
    }
    if (state === ChannelStatus.Open && !queue.length && send(data)) return;
    if (queued.value + data.length > limit) {
      discard();
      return;
    }
    queue.push(data);
    queued.value += data.length;
    flush();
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
    discard,
    discarding: computed(() => discarding.value),
    pending: computed(() => queued.value > 0),
  };
}
