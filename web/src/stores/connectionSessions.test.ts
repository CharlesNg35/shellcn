import { flushPromises } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createPinia, setActivePinia } from "pinia";
import { installFetch } from "../test/fetchMock";
import { registerConnectionCleanup } from "./connectionCleanup";
import { useConnectionSessionsStore } from "./connectionSessions";
import {
  CONNECTION_SESSION_HEARTBEAT_MS,
  MAX_LIVE_CONNECTION_SESSIONS,
} from "./sessionLimits";
import { closeScope, useCloseGuardsStore } from "./closeGuards";
import { useWorkspaceStore } from "./workspace";
import { useStreamChannelsStore } from "./streamChannels";

let requests: Array<{ url: string; init?: RequestInit }>;

beforeEach(() => {
  vi.useFakeTimers();
  setActivePinia(createPinia());
  requests = [];
  installFetch((url, init) => {
    requests.push({ url, init });
    return {
      body: {
        state: "connected",
        channels: 0,
        streams: 0,
        lastSeen: "2026-05-28T00:00:00Z",
      },
    };
  });
});

afterEach(() => {
  useConnectionSessionsStore().stop();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("connection sessions store", () => {
  it("keeps all connected backend sessions alive from one lifecycle owner", async () => {
    const store = useConnectionSessionsStore();
    const ws = useWorkspaceStore();
    store.start();

    expect(await store.connect("c1")).toBe(true);
    expect(await store.connect("c2")).toBe(true);
    expect(ws.isConnected("c1")).toBe(true);
    expect(ws.isConnected("c2")).toBe(true);

    await vi.advanceTimersByTimeAsync(CONNECTION_SESSION_HEARTBEAT_MS);

    const posts = requests.filter((request) => request.init?.method === "POST");
    expect(posts.map((request) => request.url)).toEqual([
      "/api/connections/c1/session",
      "/api/connections/c2/session",
      "/api/connections/c1/session",
      "/api/connections/c2/session",
    ]);
  });

  it("disconnects one connection without clearing the others", async () => {
    const store = useConnectionSessionsStore();
    const ws = useWorkspaceStore();
    store.start();

    await store.connect("c1");
    await store.connect("c2");
    await store.disconnect("c1");

    expect(ws.isConnected("c1")).toBe(false);
    expect(ws.isConnected("c2")).toBe(true);
    expect(
      requests.some(
        (request) =>
          request.url === "/api/connections/c1/session" &&
          request.init?.method === "DELETE",
      ),
    ).toBe(true);
  });

  it("runs registered connection cleanup when a connection is disconnected", async () => {
    const cleanup = vi.fn();
    const unregister = registerConnectionCleanup(cleanup);
    const store = useConnectionSessionsStore();
    store.start();

    await store.connect("c1");
    await store.disconnect("c1");

    expect(cleanup).toHaveBeenCalledWith("c1");
    unregister();
  });

  it("does not evict a session holding guarded work", async () => {
    const store = useConnectionSessionsStore();
    const ws = useWorkspaceStore();
    store.start();
    useCloseGuardsStore().set(
      closeScope("view", "c0", "tab-1"),
      "g1",
      "The query editor has an open transaction that will be rolled back.",
    );

    for (let i = 0; i < MAX_LIVE_CONNECTION_SESSIONS + 1; i += 1) {
      expect(await store.connect(`c${i}`)).toBe(true);
    }

    expect(ws.isConnected("c0")).toBe(true);
    expect(ws.isConnected("c1")).toBe(false);
  });

  it("caps frontend live connection sessions and closes the oldest extras", async () => {
    const store = useConnectionSessionsStore();
    const ws = useWorkspaceStore();
    store.start();

    for (let i = 0; i < MAX_LIVE_CONNECTION_SESSIONS + 2; i += 1) {
      expect(await store.connect(`c${i}`)).toBe(true);
    }

    expect(store.connectedIds()).toHaveLength(MAX_LIVE_CONNECTION_SESSIONS);
    expect(ws.isConnected("c0")).toBe(false);
    expect(ws.isConnected("c1")).toBe(false);
    expect(ws.isConnected(`c${MAX_LIVE_CONNECTION_SESSIONS + 1}`)).toBe(true);
    expect(
      requests
        .filter((request) => request.init?.method === "DELETE")
        .map((request) => request.url),
    ).toEqual(["/api/connections/c0/session", "/api/connections/c1/session"]);
  });

  it("asks before unloading and best-effort closes live sessions on pagehide", async () => {
    const store = useConnectionSessionsStore();
    store.start();
    await store.connect("c1");
    await store.connect("c2");

    const beforeUnload = new Event("beforeunload", {
      cancelable: true,
    }) as BeforeUnloadEvent;
    window.dispatchEvent(beforeUnload);
    expect(beforeUnload.defaultPrevented).toBe(true);

    window.dispatchEvent(new Event("pagehide"));
    await Promise.resolve();

    const deletes = requests.filter(
      (request) => request.init?.method === "DELETE",
    );
    expect(deletes.map((request) => request.url)).toEqual([
      "/api/connections/c1/session",
      "/api/connections/c2/session",
    ]);
    expect(deletes.every((request) => request.init?.keepalive)).toBe(true);
  });

  it("shows a connection as disconnected once a stream ends for lost access", async () => {
    const store = useConnectionSessionsStore();
    const ws = useWorkspaceStore();
    const streams = useStreamChannelsStore();
    store.start();
    await store.connect("c1");
    installFetch((url, init) => {
      requests.push({ url, init });
      return { body: { state: "idle", channels: 0, streams: 0 } };
    });
    const socket = new AccessSocket();
    streams.ensure("c1:shell", () => socket);
    socket.emit("open");
    socket.emit("close", {
      code: 4403,
      reason: "Your access to this connection has ended.",
    });
    await vi.waitFor(() => expect(ws.isConnected("c1")).toBe(false));
    expect(
      requests.some(
        (r) =>
          r.url === "/api/connections/c1/session" &&
          (r.init?.method ?? "GET") === "GET",
      ),
    ).toBe(true);
  });

  it("does not ask about a connection whose delete ended its streams", async () => {
    const store = useConnectionSessionsStore();
    const ws = useWorkspaceStore();
    const streams = useStreamChannelsStore();
    store.start();
    await store.connect("c1");
    installFetch((url, init) => {
      requests.push({ url, init });
      return { body: { state: "idle", channels: 0, streams: 0 } };
    });
    const socket = new AccessSocket();
    streams.ensure("c1:shell", () => socket);
    socket.emit("open");
    const before = requests.length;
    await store.deleteConnection("c1", async () => {
      socket.emit("close", {
        code: 4403,
        reason: "Your access to this connection has ended.",
      });
      await flushPromises();
    });
    await flushPromises();
    expect(ws.isConnected("c1")).toBe(false);
    expect(
      requests
        .slice(before)
        .filter(
          (r) =>
            r.url === "/api/connections/c1/session" &&
            (r.init?.method ?? "GET") === "GET",
        ),
    ).toEqual([]);
  });

  it("forgets nothing when the delete fails", async () => {
    const store = useConnectionSessionsStore();
    const ws = useWorkspaceStore();
    store.start();
    await store.connect("c1");
    await expect(
      store.deleteConnection("c1", () => Promise.reject(new Error("in use"))),
    ).rejects.toThrow("in use");
    expect(ws.isConnected("c1")).toBe(true);
  });

  it("leaves the connection alone when a stream ends for another reason", async () => {
    const store = useConnectionSessionsStore();
    const ws = useWorkspaceStore();
    const streams = useStreamChannelsStore();
    store.start();
    await store.connect("c1");
    const before = requests.length;
    const socket = new AccessSocket();
    streams.ensure("c1:shell", () => socket);
    socket.emit("open");
    socket.emit("close", { code: 4404, reason: "no such route" });
    await vi.advanceTimersByTimeAsync(10);
    expect(requests.length).toBe(before);
    expect(ws.isConnected("c1")).toBe(true);
  });
});

class AccessSocket {
  readyState = 1;
  private handlers: Record<string, ((ev: unknown) => void)[]> = {};
  send(): void {}
  close(): void {
    this.readyState = 3;
  }
  addEventListener(type: string, listener: (ev: unknown) => void): void {
    (this.handlers[type] ??= []).push(listener);
  }
  emit(type: string, ev?: unknown): void {
    for (const fn of this.handlers[type] ?? []) fn(ev);
  }
}
