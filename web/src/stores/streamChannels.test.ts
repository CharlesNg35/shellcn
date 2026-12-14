import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { setActivePinia, createPinia } from "pinia";
import { useStreamChannelsStore, type SocketLike } from "./streamChannels";
import { useConnectionStatusStore } from "./connectionStatus";
import { useLiveBudgetStore } from "./liveBudget";
import { STREAM_CHANNEL_RELEASE_GRACE_MS } from "./sessionLimits";

class FakeSocket implements SocketLike {
  sent: string[] = [];
  closed = false;
  readyState = 1; // OPEN
  private handlers: Record<string, ((ev: unknown) => void)[]> = {};

  send(data: string): void {
    this.sent.push(data);
  }
  close(): void {
    this.closed = true;
    this.readyState = 3; // CLOSED
  }
  addEventListener(type: string, listener: (ev: unknown) => void): void {
    (this.handlers[type] ??= []).push(listener);
  }
  emit(type: string, ev?: unknown): void {
    for (const fn of this.handlers[type] ?? []) fn(ev);
  }
}

beforeEach(() => {
  localStorage.clear();
  setActivePinia(createPinia());
});

describe("stream channels store", () => {
  it("opens a channel once and reuses it", () => {
    const store = useStreamChannelsStore();
    let created = 0;
    const factory = () => {
      created++;
      return new FakeSocket();
    };
    store.ensure("k", factory);
    store.ensure("k", factory);
    expect(created).toBe(1);
  });

  it("delivers frames to subscribers and buffers them", () => {
    const store = useStreamChannelsStore();
    const socket = new FakeSocket();
    store.ensure("k", () => socket);
    const received: string[] = [];
    const unsub = store.subscribe("k", (d) => received.push(d));

    socket.emit("open");
    socket.emit("message", { data: "line-1" });
    socket.emit("message", { data: "line-2" });

    expect(store.status("k")).toBe("open");
    expect(received).toEqual(["line-1", "line-2"]);
    expect(store.buffer("k")).toEqual(["line-1", "line-2"]);

    unsub();
    socket.emit("message", { data: "line-3" });
    expect(received).toEqual(["line-1", "line-2"]); // detached
    expect(store.buffer("k")).toContain("line-3"); // channel still alive
  });

  it("stamps running offsets only on a measured channel, past replay eviction", () => {
    const store = useStreamChannelsStore();
    const first = new FakeSocket();
    store.ensure("m", () => first, {
      bufferLimit: 1,
      measure: (d) => d.length * 10,
    });
    const plainSocket = new FakeSocket();
    store.ensure("plain", () => plainSocket);
    const seen: Array<[number | undefined, number | undefined]> = [];
    store.subscribe("m", (_d, f) => seen.push([f.socket, f.end]));

    first.emit("message", { data: "ab" });
    first.emit("message", { data: "c" });
    expect(seen.map(([, end]) => end)).toEqual([20, 30]);
    expect(store.frames("m").map((f) => f.end)).toEqual([30]);

    const fresh = new FakeSocket();
    store.reopen("m", () => fresh);
    fresh.emit("message", { data: "d" });
    const [socketA] = seen[0];
    const [socketB, end] = seen[2];
    expect(socketB).not.toBe(socketA);
    expect(end).toBe(10);

    const plain: Array<[number | undefined, number | undefined]> = [];
    store.subscribe("plain", (_d, f) => plain.push([f.socket, f.end]));
    plainSocket.emit("message", { data: "x" });
    expect(plain).toEqual([[undefined, undefined]]);
  });

  it("reflects error/close status and closes cleanly", () => {
    const store = useStreamChannelsStore();
    const live = useConnectionStatusStore();
    const socket = new FakeSocket();
    live.connected("conn");
    store.ensure("conn:k", () => socket);

    socket.emit("error");
    expect(store.status("conn:k")).toBe("error");
    expect(live.get("conn")?.state).toBe("connected");

    store.send("conn:k", "ping");
    expect(socket.sent).toEqual(["ping"]);

    store.close("conn:k");
    expect(socket.closed).toBe(true);
    expect(store.status("conn:k")).toBeUndefined();
  });

  it("drops sends on a socket that is not open", () => {
    const store = useStreamChannelsStore();
    const socket = new FakeSocket();
    socket.readyState = 0; // CONNECTING
    store.ensure("conn:k", () => socket);
    store.send("conn:k", "early");
    expect(socket.sent).toEqual([]);

    socket.readyState = 1; // OPEN
    store.send("conn:k", "now");
    expect(socket.sent).toEqual(["now"]);
  });

  it("sends once a connecting socket opens", async () => {
    const store = useStreamChannelsStore();
    const socket = new FakeSocket();
    socket.readyState = 0; // CONNECTING
    store.ensure("conn:k", () => socket);

    const sent = store.sendWhenOpen("conn:k", "ready", {
      attempts: 5,
      intervalMs: 1,
    });
    await new Promise((resolve) => setTimeout(resolve, 0));
    socket.readyState = 1;
    socket.emit("open");

    await expect(sent).resolves.toBe(true);
    expect(socket.sent).toEqual(["ready"]);
  });

  it("does not wait after a channel closes", async () => {
    const store = useStreamChannelsStore();
    const socket = new FakeSocket();
    socket.readyState = 0; // CONNECTING
    store.ensure("conn:k", () => socket);
    socket.emit("close");

    await expect(
      store.sendWhenOpen("conn:k", "late", { attempts: 5, intervalMs: 1 }),
    ).resolves.toBe(false);
    expect(socket.sent).toEqual([]);
  });

  it("closeWhere tears down matching channels only", () => {
    const store = useStreamChannelsStore();
    const a = new FakeSocket();
    const b = new FakeSocket();
    store.ensure("conn1:logs", () => a);
    store.ensure("conn2:logs", () => b);
    store.closeWhere((key) => key.startsWith("conn1:"));
    expect(a.closed).toBe(true);
    expect(b.closed).toBe(false);
  });

  it("closes all channels for a connection", () => {
    const store = useStreamChannelsStore();
    const redis0 = new FakeSocket();
    const clusterShell = new FakeSocket();
    const redisInfo = new FakeSocket();
    const other = new FakeSocket();

    store.ensure("conn:redis.terminal:database=0", () => redis0);
    store.ensure("conn:kubernetes.cluster.shell:", () => clusterShell);
    store.ensure("conn:redis.info:", () => redisInfo);
    store.ensure("other:redis.terminal:database=0", () => other);

    store.closeForConnection("conn");

    expect(redis0.closed).toBe(true);
    expect(clusterShell.closed).toBe(true);
    expect(redisInfo.closed).toBe(true);
    expect(other.closed).toBe(false);
  });

  it("ignores late events from a socket the key no longer owns", () => {
    const store = useStreamChannelsStore();
    const old = new FakeSocket();
    store.ensure("k", () => old);
    old.emit("open");
    store.close("k");
    const fresh = new FakeSocket();
    store.ensure("k", () => fresh);
    fresh.emit("open");

    old.emit("error");
    old.emit("close", { code: 1006, reason: "old socket gone" });
    old.emit("message", { data: "stale" });

    expect(store.status("k")).toBe("open");
    expect(store.closeCode("k")).toBeUndefined();
    expect(store.reason("k")).toBeUndefined();
    expect(store.buffer("k")).toEqual([]);
  });
});

describe("stream channel lifecycle", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("closes a channel once the last holder has been gone for the grace period", () => {
    const store = useStreamChannelsStore();
    const socket = new FakeSocket();
    store.ensure("c:k", () => socket);
    const releaseA = store.acquire("c:k");
    const releaseB = store.acquire("c:k");

    releaseA();
    vi.advanceTimersByTime(STREAM_CHANNEL_RELEASE_GRACE_MS * 2);
    expect(socket.closed).toBe(false);

    releaseB();
    releaseB();
    vi.advanceTimersByTime(STREAM_CHANNEL_RELEASE_GRACE_MS - 1);
    expect(socket.closed).toBe(false);
    vi.advanceTimersByTime(1);
    expect(socket.closed).toBe(true);
    expect(store.has("c:k")).toBe(false);
    expect(useLiveBudgetStore().has("c:k")).toBe(false);
  });

  it("keeps the session when a holder re-acquires within the grace period", () => {
    const store = useStreamChannelsStore();
    const socket = new FakeSocket();
    store.ensure("c:k", () => socket);
    store.acquire("c:k")();
    vi.advanceTimersByTime(STREAM_CHANNEL_RELEASE_GRACE_MS / 2);
    const release = store.acquire("c:k");
    vi.advanceTimersByTime(STREAM_CHANNEL_RELEASE_GRACE_MS * 2);
    expect(socket.closed).toBe(false);
    release();
    vi.advanceTimersByTime(STREAM_CHANNEL_RELEASE_GRACE_MS);
    expect(socket.closed).toBe(true);
  });

  it("reopens a shared channel without dropping sibling subscribers", () => {
    const store = useStreamChannelsStore();
    const first = new FakeSocket();
    store.ensure("c:metrics", () => first);
    const a: string[] = [];
    const b: string[] = [];
    store.subscribe("c:metrics", (d) => a.push(d));
    store.subscribe("c:metrics", (d) => b.push(d));
    first.emit("open");

    const second = new FakeSocket();
    store.reopen("c:metrics", () => second);
    expect(first.closed).toBe(true);
    first.emit("close", { reason: "stale" });
    expect(store.status("c:metrics")).toBe("connecting");

    second.emit("open");
    second.emit("message", { data: "frame-after-reconnect" });
    expect(a).toEqual(["frame-after-reconnect"]);
    expect(b).toEqual(["frame-after-reconnect"]);
    expect(store.status("c:metrics")).toBe("open");
  });

  it("keeps a bounded replay buffer with receive times", () => {
    const store = useStreamChannelsStore();
    const socket = new FakeSocket();
    store.ensure("c:k", () => socket, { bufferLimit: 3 });
    vi.setSystemTime(1_000);
    for (let i = 0; i < 10; i += 1) {
      socket.emit("message", { data: `f${i}` });
    }
    expect(store.buffer("c:k")).toEqual(["f7", "f8", "f9"]);
    expect(store.frames("c:k")[0].receivedAt).toBe(1_000);
  });

  it("bounds the replay buffer by size and always keeps the newest frame", () => {
    const store = useStreamChannelsStore();
    const socket = new FakeSocket();
    store.ensure("c:k", () => socket, { bufferLimit: 256, bufferBytes: 200 });
    for (let i = 0; i < 10; i += 1) {
      socket.emit("message", { data: `${i}`.padEnd(40, ".") });
    }
    expect(store.buffer("c:k").map((f) => f[0])).toEqual(["8", "9"]);
    socket.emit("message", { data: "x".repeat(500) });
    expect(store.buffer("c:k")).toEqual(["x".repeat(500)]);
    socket.emit("message", { data: "y" });
    expect(store.buffer("c:k")).toEqual(["y"]);
  });

  it("evicts the least recently used hidden channel past the budget", () => {
    const budget = useLiveBudgetStore();
    budget.limit = 2;
    const store = useStreamChannelsStore();
    const sockets = [new FakeSocket(), new FakeSocket(), new FakeSocket()];
    store.ensure("c:a", () => sockets[0], { title: "A" });
    store.ensure("c:b", () => sockets[1], { title: "B" });
    store.setVisible("c:a", "holder", true);
    store.ensure("c:c", () => sockets[2], { title: "C" });

    expect(sockets[0].closed).toBe(false);
    expect(sockets[1].closed).toBe(true);
    expect(store.status("c:b")).toBe("evicted");
    expect(store.reason("c:b")).toContain("save resources");
    expect(store.isLive("c:b")).toBe(false);

    const again = new FakeSocket();
    store.ensure("c:b", () => again);
    expect(store.status("c:b")).toBe("connecting");
  });

  it("keeps sibling holders' protection across an error and reconnect", () => {
    const budget = useLiveBudgetStore();
    budget.limit = 2;
    const store = useStreamChannelsStore();
    const shared = new FakeSocket();
    store.ensure("c:shared", () => shared, { title: "Shared" });
    store.setVisible("c:shared", "dashboard", true);
    store.setVisible("c:shared", "detail", true);

    shared.emit("error");
    const reopened = new FakeSocket();
    store.reopen("c:shared", () => reopened);
    store.setVisible("c:shared", "detail", false);

    const others = [new FakeSocket(), new FakeSocket()];
    store.ensure("c:x", () => others[0], { title: "X" });
    store.ensure("c:y", () => others[1], { title: "Y" });

    expect(reopened.closed).toBe(false);
    expect(store.status("c:x")).toBe("evicted");
  });
});
