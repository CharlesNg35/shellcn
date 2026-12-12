import { computed, onMounted, onUnmounted, ref, watch } from "vue";
import {
  channelKey,
  prepareStream,
  type ResolveContext,
} from "../api/dataSource";
import {
  useStreamChannelsStore,
  type ChannelStatus,
  type StreamFrame,
} from "../stores/streamChannels";
import { useConnectionStatusStore } from "../stores/connectionStatus";
import type { DataSource } from "../types/projection";
import { usePanelActive, usePanelLive } from "./panelLifecycle";

export interface UseStreamOptions {
  keySuffix?: string;
  replayLimit?: number;
  // Holds the session like a user pin while true, e.g. while closing it would
  // roll back an open transaction; the live budget never evicts it.
  keepLive?: () => boolean;
}

export type StreamFrameHandler = (data: string, frame: StreamFrame) => void;

// Wires a panel to a store-owned channel. A channel that is already live (the
// panel was re-mounted, or a sibling panel shares the source) is re-attached and
// its buffer replayed without minting a new ticket. The panel holds the channel
// while mounted, so a KeepAlive-hidden panel keeps its session; unmounting
// releases it, and the store closes the socket once nobody holds it.
export function useStream(
  connectionId: string,
  source: DataSource | undefined,
  ctx: ResolveContext,
  onFrame?: StreamFrameHandler,
  options: UseStreamOptions = {},
) {
  const store = useStreamChannelsStore();
  const live = useConnectionStatusStore();
  const panel = usePanelLive();
  const active = usePanelActive();
  const holder = Symbol("stream-holder");
  const key = ref<string | null>(null);
  const localError = ref<string | null>(
    source ? null : "No stream route configured.",
  );
  let pendingConnect: Promise<void> | null = null;
  let unsub: (() => void) | undefined;
  let release: (() => void) | undefined;
  let attachedTo: unknown;
  let connectGeneration = 0;
  let disposed = false;

  const error = computed(
    () =>
      localError.value ??
      (key.value ? store.reason(key.value) : undefined) ??
      live.get(connectionId)?.reason ??
      null,
  );

  const pinned = computed(
    () => panel.pinned.value || (options.keepLive?.() ?? false),
  );

  function scopedKey(base: string): string {
    return options.keySuffix ? `${base}:${options.keySuffix}` : base;
  }

  function syncPresence(): void {
    if (!key.value || !release) return;
    store.setVisible(key.value, holder, active.value);
    store.setPinned(key.value, holder, pinned.value);
  }

  function detach(): void {
    unsub?.();
    unsub = undefined;
    if (key.value && release) {
      store.setVisible(key.value, holder, false);
      store.setPinned(key.value, holder, false);
    }
    release?.();
    release = undefined;
    attachedTo = undefined;
  }

  function attach(k: string): void {
    if (key.value === k && release && attachedTo === store.token(k)) {
      syncPresence();
      return;
    }
    detach();
    key.value = k;
    release = store.acquire(k);
    attachedTo = store.token(k);
    if (onFrame)
      for (const frame of store.frames(k)) onFrame(frame.data, frame);
    unsub = store.subscribe(k, (data, frame) => onFrame?.(data, frame));
    syncPresence();
  }

  async function connect(force = false): Promise<void> {
    if (!force && pendingConnect) return pendingConnect;
    const generation = ++connectGeneration;
    const run = connectOnce(force, generation);
    pendingConnect = run;
    try {
      await run;
    } finally {
      if (pendingConnect === run) pendingConnect = null;
    }
  }

  async function connectOnce(force: boolean, generation: number) {
    if (!source) {
      localError.value = "No stream route configured.";
      return;
    }
    try {
      localError.value = null;
      const target = scopedKey(channelKey(connectionId, source, ctx));
      if (!force && store.isLive(target)) {
        attach(target);
        return;
      }
      const handle = await prepareStream(connectionId, source, ctx);
      if (disposed || generation !== connectGeneration) return;
      const handleKey = scopedKey(handle.key);
      const factory = () => new WebSocket(handle.url) as never;
      const channelOptions = {
        title: panel.title.value,
        bufferLimit: options.replayLimit,
      };
      if (force) store.reopen(handleKey, factory, channelOptions);
      else store.ensure(handleKey, factory, channelOptions);
      attach(handleKey);
    } catch (e) {
      if (!disposed) localError.value = (e as Error).message;
    }
  }

  watch([active, pinned], syncPresence);

  onMounted(() => void connect());

  onUnmounted(() => {
    disposed = true;
    connectGeneration += 1;
    detach();
  });

  const status = computed<ChannelStatus>(() =>
    key.value
      ? (store.status(key.value) ?? "connecting")
      : error.value
        ? "error"
        : "connecting",
  );

  function send(data: string): boolean {
    return key.value ? store.send(key.value, data) : false;
  }

  function reconnect(): Promise<void> {
    return connect(true);
  }

  return { status, error, send, reconnect, active };
}
