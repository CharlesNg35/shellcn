import {
  computed,
  inject,
  onMounted,
  onUnmounted,
  ref,
  watch,
  type InjectionKey,
  type Ref,
} from "vue";
import { ApiError } from "../api/client";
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

// Provided by a container that can reload its panel (a dashboard cell): a
// panel mounted after a reload opens a fresh channel instead of re-attaching
// the live one and replaying its buffer.
export const STREAM_RELOAD: InjectionKey<Readonly<Ref<number>>> =
  Symbol("stream-reload");

export interface UseStreamOptions {
  keySuffix?: string;
  replayLimit?: number;
  // Holds the session like a user pin while true, e.g. while closing it would
  // roll back an open transaction; the live budget never evicts it.
  keepLive?: () => boolean;
  // Caps the replayed frames by approximate heap size too.
  replayBytes?: number;
  // Stamps frames with running per-socket offsets (see ChannelOptions.measure).
  measure?: (data: string) => number;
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

  const connecting = ref(false);
  // HTTP status of a refused ticket, so callers can tell "forbidden" from "down".
  const failureStatus = ref<number | undefined>(undefined);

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
    connecting.value = true;
    try {
      await run;
    } finally {
      if (pendingConnect === run) {
        pendingConnect = null;
        connecting.value = false;
      }
    }
  }

  async function connectOnce(force: boolean, generation: number) {
    if (!source) {
      localError.value = "No stream route configured.";
      return;
    }
    try {
      localError.value = null;
      failureStatus.value = undefined;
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
        bufferBytes: options.replayBytes,
        measure: options.measure,
      };
      if (force) store.reopen(handleKey, factory, channelOptions);
      else store.ensure(handleKey, factory, channelOptions);
      attach(handleKey);
    } catch (e) {
      if (disposed) return;
      localError.value = (e as Error).message;
      failureStatus.value = e instanceof ApiError ? e.status : undefined;
    }
  }

  watch([active, pinned], syncPresence);

  const reloads = inject(STREAM_RELOAD, null);
  onMounted(() => void connect((reloads?.value ?? 0) > 0));

  onUnmounted(() => {
    disposed = true;
    connectGeneration += 1;
    detach();
  });

  // A key whose channel was closed underneath us (scope change, session close)
  // has no status any more: that is a closed stream, not a pending one. While a
  // connect is in flight there is no key yet, and an old connection failure must
  // not read as this attempt failing.
  const status = computed<ChannelStatus>(() => {
    if (key.value) return store.status(key.value) ?? "closed";
    if (connecting.value) return "connecting";
    return error.value ? "error" : "connecting";
  });

  function send(data: string): boolean {
    return key.value ? store.send(key.value, data) : false;
  }

  function reconnect(): Promise<void> {
    return connect(true);
  }

  const closeCode = computed(() =>
    key.value ? store.closeCode(key.value) : undefined,
  );

  return { status, error, closeCode, failureStatus, send, reconnect, active };
}
