import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createPinia, setActivePinia } from "pinia";
import { watch } from "vue";
import { installFetch } from "@/test/fetchMock";
import { TransferState } from "./types";
import { useTransferStore } from "./useTransferStore";
import { CROSS_TRANSFER_POLL_MS } from "./crossTransfer";

const req = {
  mode: "copy" as const,
  source: { connectionId: "a", listing: "x.list", params: {} },
  items: [{ path: "/r.txt", isDir: false, size: 4 }],
  target: { connectionId: "b", listing: "y.list", params: {} },
  folder: "/in",
};

interface Sent {
  url: string;
  method: string;
  body?: Record<string, unknown>;
}

function server(statuses: Record<string, unknown>[], conflictFirst = false) {
  const sent: Sent[] = [];
  let polls = 0;
  installFetch((url, init) => {
    const method = init?.method ?? "GET";
    const body = init?.body ? JSON.parse(String(init.body)) : undefined;
    sent.push({ url, method, body });
    if (method === "POST") {
      if (conflictFirst && body.conflict === "fail")
        return {
          status: 409,
          body: { error: "r.txt already exists", conflicts: ["r.txt"] },
        };
      return { status: 202, body: { id: "j1" } };
    }
    if (method === "DELETE") return { status: 204, body: null };
    return { body: statuses[Math.min(polls++, statuses.length - 1)] };
  });
  return sent;
}

beforeEach(() => {
  setActivePinia(createPinia());
  vi.useFakeTimers();
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("cross-connection transfers", () => {
  it("follow the server's job to its end and refresh both sides of a move", async () => {
    server([
      { id: "j1", done: false, files: 0, folders: 0, bytes: 2 },
      {
        id: "j1",
        done: true,
        outcome: "complete",
        files: 1,
        folders: 0,
        bytes: 4,
      },
    ]);
    const store = useTransferStore();
    const changed: string[] = [];
    watch(
      () => store.lastChange,
      (c) => c && changed.push(`${c.connectionId}:${c.dir}`),
      { flush: "sync" },
    );
    store.crossTransfer({ ...req, mode: "move" }, "r.txt");
    const t = store.transfers[0]!;
    expect(t.kind).toBe("move");
    await vi.advanceTimersByTimeAsync(CROSS_TRANSFER_POLL_MS);
    expect(t.loaded).toBe(2);
    await vi.advanceTimersByTimeAsync(CROSS_TRANSFER_POLL_MS);
    expect(t.state).toBe(TransferState.Done);
    expect(t.size).toBe(4);
    expect(changed).toEqual(["b:/in", "a:/"]);
    expect(store.settled).toMatchObject({
      kind: "move",
      names: ["r.txt"],
      targetConnectionId: "b",
    });
  });

  it("hold on a name clash, then keep both when asked", async () => {
    const sent = server(
      [
        {
          id: "j1",
          done: true,
          outcome: "complete",
          files: 1,
          folders: 0,
          bytes: 4,
        },
      ],
      true,
    );
    const store = useTransferStore();
    store.crossTransfer(req, "r.txt", "checked");
    await vi.advanceTimersByTimeAsync(0);
    const t = store.transfers[0]!;
    expect(t.state).toBe(TransferState.Conflict);
    expect(t.error).toContain("already exists");
    store.keepBoth(t.id);
    await vi.advanceTimersByTimeAsync(CROSS_TRANSFER_POLL_MS);
    expect(t.state).toBe(TransferState.Done);
    expect(
      sent.filter((s) => s.method === "POST").map((s) => s.body!.conflict),
    ).toEqual(["fail", "keep_both"]);
  });

  it("report the server's failure", async () => {
    server([
      {
        id: "j1",
        done: true,
        outcome: "failed",
        error: "disk full",
        files: 0,
        folders: 0,
        bytes: 0,
      },
    ]);
    const store = useTransferStore();
    store.crossTransfer(req, "r.txt");
    await vi.advanceTimersByTimeAsync(CROSS_TRANSFER_POLL_MS);
    expect(store.transfers[0]!.state).toBe(TransferState.Failed);
    expect(store.transfers[0]!.error).toContain("disk full");
  });

  it("retry into what the first attempt left, without asking about it", async () => {
    const sent = server([
      {
        id: "j1",
        done: true,
        outcome: "failed",
        error: "the connection dropped",
        files: 1,
        folders: 1,
        bytes: 3,
      },
    ]);
    const store = useTransferStore();
    store.crossTransfer({ ...req, items: [{ path: "/d", isDir: true }] }, "d");
    await vi.advanceTimersByTimeAsync(CROSS_TRANSFER_POLL_MS);
    const t = store.transfers[0]!;
    expect(t.state).toBe(TransferState.Failed);
    expect(t.fatal).toBeFalsy();
    store.retry(t.id);
    await vi.advanceTimersByTimeAsync(0);
    const posts = sent.filter((s) => s.method === "POST");
    expect(posts.map((p) => p.body?.resume)).toEqual([undefined, true]);
    expect(posts[1]!.body?.conflict).toBe("fail");
  });

  it("offer no retry for a failure that would happen again", async () => {
    server([
      {
        id: "j1",
        done: true,
        outcome: "failed",
        error: "big.bin is larger than b accepts in one file",
        final: true,
        files: 0,
        folders: 0,
        bytes: 0,
      },
    ]);
    const store = useTransferStore();
    store.crossTransfer(req, "big.bin");
    await vi.advanceTimersByTimeAsync(CROSS_TRANSFER_POLL_MS);
    const t = store.transfers[0]!;
    expect(t.state).toBe(TransferState.Failed);
    expect(t.fatal).toBe(true);
    expect(t.error).toContain("big.bin is larger");
  });

  it("cancel on the server when the user cancels", async () => {
    const sent = server([
      { id: "j1", done: false, files: 0, folders: 0, bytes: 0 },
    ]);
    const store = useTransferStore();
    store.crossTransfer(req, "r.txt");
    await vi.advanceTimersByTimeAsync(0);
    store.cancel(store.transfers[0]!.id);
    await vi.advanceTimersByTimeAsync(CROSS_TRANSFER_POLL_MS);
    expect(store.transfers[0]!.state).toBe(TransferState.Cancelled);
    expect(
      sent.some(
        (s) => s.method === "DELETE" && s.url.endsWith("/api/transfers/j1"),
      ),
    ).toBe(true);
  });

  it("shows what landed even when the transfer then fails", async () => {
    server([
      {
        id: "j1",
        done: false,
        files: 1,
        folders: 1,
        bytes: 3,
        current: "/d/b.txt",
      },
      {
        id: "j1",
        done: true,
        outcome: "failed",
        error: "Moved what it could, but kept /d",
        files: 1,
        folders: 1,
        bytes: 3,
      },
    ]);
    const store = useTransferStore();
    const changed: string[] = [];
    watch(
      () => store.lastChange,
      (c) => c && changed.push(`${c.connectionId}:${c.dir}`),
      { flush: "sync" },
    );
    store.crossTransfer(
      { ...req, mode: "move", items: [{ path: "/d", isDir: true }] },
      "d",
    );
    const t = store.transfers[0]!;
    await vi.advanceTimersByTimeAsync(CROSS_TRANSFER_POLL_MS);
    expect(t).toMatchObject({
      loaded: 3,
      files: 1,
      current: "/d/b.txt",
      size: 0,
    });
    await vi.advanceTimersByTimeAsync(CROSS_TRANSFER_POLL_MS);
    expect(t.state).toBe(TransferState.Failed);
    expect(t.error).toContain("kept /d");
    expect(changed).toEqual(["b:/in", "a:/"]);
  });
});
