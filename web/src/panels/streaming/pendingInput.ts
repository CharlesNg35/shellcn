import { computed, ref, watch, type Ref } from "vue";
import { ChannelStatus } from "@/stores/streamChannels";

// Enough for a typed command or a short paste; anything past it is dropped
// rather than replayed into a shell the user can no longer see the state of.
export const PENDING_INPUT_LIMIT = 4096;

// Holds keystrokes typed while a stream is still connecting and flushes them,
// in order, once it opens. Input is discarded if the stream fails or closes.
export function usePendingInput(
  status: Readonly<Ref<ChannelStatus>>,
  send: (data: string) => boolean,
  limit = PENDING_INPUT_LIMIT,
) {
  const queue: string[] = [];
  const queued = ref(0);

  function clear(): void {
    queue.length = 0;
    queued.value = 0;
  }

  function flush(): void {
    while (queue.length && status.value === ChannelStatus.Open) {
      if (!send(queue[0])) return;
      queued.value -= queue.shift()!.length;
    }
  }

  function write(data: string): void {
    if (status.value === ChannelStatus.Open && !queue.length) {
      if (send(data)) return;
    } else if (
      status.value !== ChannelStatus.Connecting &&
      status.value !== ChannelStatus.Open
    ) {
      return;
    }
    if (queued.value + data.length > limit) return;
    queue.push(data);
    queued.value += data.length;
    flush();
  }

  watch(
    status,
    (next) => {
      if (next === ChannelStatus.Open) flush();
      else if (next !== ChannelStatus.Connecting) clear();
    },
    { flush: "sync" },
  );

  return { write, clear, pending: computed(() => queued.value > 0) };
}
