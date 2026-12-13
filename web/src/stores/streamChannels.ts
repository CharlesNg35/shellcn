import { defineStore } from "pinia";
import { reactive } from "vue";
import { RingBuffer } from "@/lib/ringBuffer";
import {
  STREAM_CHANNEL_BUFFER_LIMIT,
  STREAM_CHANNEL_RELEASE_GRACE_MS,
} from "./sessionLimits";
import { useLiveBudgetStore } from "./liveBudget";
import { registerSessionCleanup } from "./session";

export const ChannelStatus = {
  Connecting: "connecting",
  Open: "open",
  Closed: "closed",
  Error: "error",
  Evicted: "evicted",
} as const;
export type ChannelStatus = (typeof ChannelStatus)[keyof typeof ChannelStatus];

// 4000 + 401 / 403: the stream's sign-in or its access to the connection ended.
export const SESSION_EXPIRED_CODE = 4401;
const ACCESS_LOSS_CODES = new Set([SESSION_EXPIRED_CODE, 4403]);

export const EVICTED_REASON = "Disconnected to save resources.";

export interface SocketLike {
  readyState: number;
  send(data: string): void;
  close(): void;
  addEventListener(type: string, listener: (ev: unknown) => void): void;
}

export interface StreamFrame {
  data: string;
  receivedAt: number;
  // The socket that delivered it, and how much that socket had delivered once
  // this frame was in, as the channel's `measure` counts it. Set only on a
  // measured channel.
  socket?: number;
  end?: number;
}

export interface ChannelOptions {
  title?: string;
  bufferLimit?: number;
  // Caps the replay buffer's approximate heap size as well as its frame count.
  bufferBytes?: number;
  // Sizes each frame for the running per-socket offset stamped on it, e.g. the
  // UTF-8 bytes a server's flow control counts. Offsets survive replay-buffer
  // eviction, so a remounted holder can still acknowledge exactly.
  measure?: (data: string) => number;
}

const WS_OPEN = 1;
let socketSeq = 0;
const DEFAULT_SEND_WAIT_ATTEMPTS = 40;
const DEFAULT_SEND_WAIT_MS = 50;

type Listener = (data: string, frame: StreamFrame) => void;

export interface SendWhenOpenOptions {
  attempts?: number;
  intervalMs?: number;
}

interface Channel {
  socket: SocketLike | null;
  listeners: Set<Listener>;
  buffer: RingBuffer<StreamFrame>;
  bufferBytes?: number;
  // UTF-16 code units held in `buffer`.
  buffered: number;
  measure?: (data: string) => number;
  // What the current socket has delivered, as `measure` counts it.
  received: number;
  refs: number;
  graceTimer?: ReturnType<typeof setTimeout>;
  title?: string;
}

function frameText(ev: unknown): string {
  const data = (ev as { data?: unknown }).data;
  return typeof data === "string" ? data : String(data ?? "");
}

// The newest frame is always kept, so a re-attached panel sees the latest one.
function remember(channel: Channel, frame: StreamFrame): void {
  const evicted = channel.buffer.push(frame);
  channel.buffered += frame.data.length - (evicted?.data.length ?? 0);
  const max = channel.bufferBytes;
  if (!max) return;
  while (channel.buffered * 2 > max && channel.buffer.size > 1) {
    channel.buffered -= channel.buffer.shift()?.data.length ?? 0;
  }
}

function forget(channel: Channel): void {
  channel.buffer.clear();
  channel.buffered = 0;
}

function bufferLimit(options: ChannelOptions): number {
  const n = options.bufferLimit ?? STREAM_CHANNEL_BUFFER_LIMIT;
  return Number.isInteger(n) && n > 0 ? n : STREAM_CHANNEL_BUFFER_LIMIT;
}

// Owns every panel stream socket. Panels acquire a channel while mounted (a
// KeepAlive-hidden panel stays mounted, so its session survives tab switches)
// and release it on unmount; the socket closes once the last holder has been
// gone for a short grace period, which lets a panel that is merely re-mounted
// (pane move, scope re-key) pick the same session back up.
export const useStreamChannelsStore = defineStore("streamChannels", () => {
  const channels = new Map<string, Channel>();
  const statuses = reactive<Record<string, ChannelStatus>>({});
  const reasons = reactive<Record<string, string>>({});
  const closeCodes = reactive<Record<string, number>>({});
  const preferredTerminalTargets = reactive<Record<string, string>>({});
  const budget = useLiveBudgetStore();
  const accessLossListeners = new Set<(key: string, code: number) => void>();

  // A stream the server ended because its user may no longer open it.
  function onAccessLoss(fn: (key: string, code: number) => void): () => void {
    accessLossListeners.add(fn);
    return () => accessLossListeners.delete(fn);
  }

  function createChannel(key: string, options: ChannelOptions): Channel {
    const channel: Channel = {
      socket: null,
      listeners: new Set(),
      buffer: new RingBuffer<StreamFrame>(bufferLimit(options)),
      bufferBytes: options.bufferBytes,
      buffered: 0,
      measure: options.measure,
      received: 0,
      refs: 0,
      title: options.title,
    };
    channels.set(key, channel);
    return channel;
  }

  function isCurrent(key: string, channel: Channel, socket: SocketLike) {
    return channels.get(key) === channel && channel.socket === socket;
  }

  function openSocket(
    key: string,
    channel: Channel,
    factory: () => SocketLike,
  ): void {
    const previous = channel.socket;
    channel.socket = null;
    previous?.close();
    const socket = factory();
    channel.socket = socket;
    channel.received = 0;
    const socketId = ++socketSeq;
    statuses[key] = ChannelStatus.Connecting;
    delete reasons[key];
    delete closeCodes[key];

    socket.addEventListener("open", () => {
      if (!isCurrent(key, channel, socket)) return;
      statuses[key] = ChannelStatus.Open;
      delete reasons[key];
    });
    socket.addEventListener("error", () => {
      if (!isCurrent(key, channel, socket)) return;
      statuses[key] = ChannelStatus.Error;
      reasons[key] = "The stream connection failed.";
      budget.unregister(key);
    });
    socket.addEventListener("close", (ev) => {
      if (!isCurrent(key, channel, socket)) return;
      statuses[key] = ChannelStatus.Closed;
      closeCodes[key] = (ev as { code?: number } | undefined)?.code ?? 1005;
      reasons[key] =
        (ev as { reason?: string } | undefined)?.reason ||
        "The connection was closed.";
      budget.unregister(key);
      if (ACCESS_LOSS_CODES.has(closeCodes[key])) {
        for (const fn of accessLossListeners) fn(key, closeCodes[key]);
      }
    });
    socket.addEventListener("message", (ev) => {
      if (!isCurrent(key, channel, socket)) return;
      const data = frameText(ev);
      const frame: StreamFrame = { data, receivedAt: Date.now() };
      if (channel.measure) {
        channel.received += channel.measure(data);
        frame.socket = socketId;
        frame.end = channel.received;
      }
      remember(channel, frame);
      for (const fn of channel.listeners) fn(frame.data, frame);
    });

    budget.register(key, { title: channel.title, evict: () => evict(key) });
  }

  function isLive(key: string): boolean {
    const channel = channels.get(key);
    if (!channel?.socket) return false;
    const current = statuses[key];
    return (
      current === ChannelStatus.Open || current === ChannelStatus.Connecting
    );
  }

  // Opens the channel's socket unless it is already live; a channel whose
  // socket died (closed, failed, evicted) is reopened in place so every holder
  // keeps receiving frames.
  function ensure(
    key: string,
    factory: () => SocketLike,
    options: ChannelOptions = {},
  ): void {
    const channel = channels.get(key) ?? createChannel(key, options);
    if (options.title) channel.title = options.title;
    channel.measure ??= options.measure;
    if (isLive(key)) return;
    forget(channel);
    openSocket(key, channel, factory);
  }

  // Replaces the socket even when it is live (an explicit reconnect). Listeners
  // and holders are kept, so sibling panels sharing the channel stay wired.
  function reopen(
    key: string,
    factory: () => SocketLike,
    options: ChannelOptions = {},
  ): void {
    const channel = channels.get(key) ?? createChannel(key, options);
    if (options.title) channel.title = options.title;
    channel.measure ??= options.measure;
    forget(channel);
    openSocket(key, channel, factory);
  }

  function evict(key: string): void {
    const channel = channels.get(key);
    if (!channel?.socket) return;
    const socket = channel.socket;
    channel.socket = null;
    socket.close();
    statuses[key] = ChannelStatus.Evicted;
    reasons[key] = EVICTED_REASON;
  }

  function acquire(key: string): () => void {
    const channel = channels.get(key);
    if (!channel) return () => {};
    channel.refs += 1;
    if (channel.graceTimer) {
      clearTimeout(channel.graceTimer);
      channel.graceTimer = undefined;
    }
    let released = false;
    return () => {
      if (released) return;
      released = true;
      if (channels.get(key) !== channel) return;
      channel.refs -= 1;
      if (channel.refs > 0) return;
      channel.graceTimer = setTimeout(() => {
        channel.graceTimer = undefined;
        if (channels.get(key) === channel && channel.refs <= 0) close(key);
      }, STREAM_CHANNEL_RELEASE_GRACE_MS);
    };
  }

  function token(key: string): unknown {
    return channels.get(key);
  }

  function holders(key: string): number {
    return channels.get(key)?.refs ?? 0;
  }

  function has(key: string): boolean {
    return channels.has(key);
  }

  function subscribe(key: string, fn: Listener): () => void {
    const channel = channels.get(key);
    if (!channel) return () => {};
    channel.listeners.add(fn);
    return () => channel.listeners.delete(fn);
  }

  function setVisible(key: string, holder: unknown, visible: boolean): void {
    budget.setVisible(key, holder, visible);
  }

  function setPinned(key: string, holder: unknown, pinned: boolean): void {
    budget.setPinned(key, holder, pinned);
  }

  function send(key: string, data: string): boolean {
    const socket = channels.get(key)?.socket;
    if (socket && socket.readyState === WS_OPEN) {
      socket.send(data);
      return true;
    }
    return false;
  }

  async function sendWhenOpen(
    key: string,
    data: string,
    options: SendWhenOpenOptions = {},
  ): Promise<boolean> {
    const attempts = options.attempts ?? DEFAULT_SEND_WAIT_ATTEMPTS;
    const intervalMs = options.intervalMs ?? DEFAULT_SEND_WAIT_MS;

    for (let i = 0; i <= attempts; i += 1) {
      const socket = channels.get(key)?.socket;
      if (socket?.readyState === WS_OPEN) {
        socket.send(data);
        return true;
      }
      const current = statuses[key];
      if (
        current === ChannelStatus.Error ||
        current === ChannelStatus.Closed ||
        current === ChannelStatus.Evicted
      ) {
        return false;
      }
      if (i < attempts) {
        await new Promise((resolve) => setTimeout(resolve, intervalMs));
      }
    }
    return false;
  }

  function frames(key: string): StreamFrame[] {
    return channels.get(key)?.buffer.toArray() ?? [];
  }

  function buffer(key: string): string[] {
    return frames(key).map((frame) => frame.data);
  }

  function status(key: string): ChannelStatus | undefined {
    return statuses[key];
  }

  function reason(key: string): string | undefined {
    return reasons[key];
  }

  function closeCode(key: string): number | undefined {
    return closeCodes[key];
  }

  function close(key: string): void {
    const channel = channels.get(key);
    if (!channel) return;
    if (channel.graceTimer) clearTimeout(channel.graceTimer);
    channels.delete(key);
    const socket = channel.socket;
    channel.socket = null;
    socket?.close();
    channel.listeners.clear();
    forget(channel);
    delete statuses[key];
    delete reasons[key];
    delete closeCodes[key];
    budget.forget(key);
  }

  function setPreferredTerminalTarget(baseKey: string, suffix: string): void {
    preferredTerminalTargets[baseKey] = suffix;
  }

  function preferredTerminalTarget(baseKey: string): string | undefined {
    return preferredTerminalTargets[baseKey];
  }

  function closeWhere(predicate: (key: string) => boolean): void {
    for (const key of [...channels.keys()]) {
      if (predicate(key)) close(key);
    }
  }

  function closeForConnection(connectionId: string): void {
    closeWhere((key) => key.startsWith(`${connectionId}:`));
  }

  function keys(): string[] {
    return [...channels.keys()];
  }

  function reset(): void {
    for (const key of [...channels.keys()]) close(key);
    for (const key of Object.keys(preferredTerminalTargets)) {
      delete preferredTerminalTargets[key];
    }
  }

  registerSessionCleanup("streamChannels", reset);

  return {
    statuses,
    ensure,
    reopen,
    evict,
    isLive,
    acquire,
    holders,
    token,
    has,
    subscribe,
    setVisible,
    setPinned,
    send,
    sendWhenOpen,
    frames,
    buffer,
    status,
    reason,
    closeCode,
    close,
    closeWhere,
    closeForConnection,
    onAccessLoss,
    keys,
    setPreferredTerminalTarget,
    preferredTerminalTarget,
    reset,
  };
});
