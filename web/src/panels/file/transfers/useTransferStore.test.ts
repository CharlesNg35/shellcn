import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { cleanupConnection } from "@/stores/connectionCleanup";
import { BUFFERED_DOWNLOAD_LIMIT } from "./download";
import {
  fromPicked,
  FolderTooLargeError,
  MAX_FOLDER_ENTRIES,
} from "./folderEntries";
import { TransferState } from "./types";
import { useTransferStore } from "./useTransferStore";

const target = {
  connectionId: "c1",
  routeId: "t.files.download",
  ctx: {},
  baseParams: {},
  pathParam: "path",
};

function streamOf(chunks: number[]): ReadableStream<Uint8Array> {
  return new ReadableStream({
    start(controller) {
      for (const n of chunks) controller.enqueue(new Uint8Array(n));
      controller.close();
    },
  });
}

beforeEach(() => {
  setActivePinia(createPinia());
  URL.createObjectURL = vi.fn(() => "blob:x");
  URL.revokeObjectURL = vi.fn();
});
afterEach(() => vi.unstubAllGlobals());

describe("transfer store downloads", () => {
  it("tracks a download's bytes and saves it when done", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(streamOf([4, 6]), {
            headers: { "Content-Length": "10" },
          }),
      ),
    );
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(() => {});
    const store = useTransferStore();
    store.download(target, "/srv/a.bin", "a.bin", 10);
    await flushPromises();

    const [t] = store.forConnection("c1");
    expect(t!.state).toBe(TransferState.Done);
    expect(t!.loaded).toBe(10);
    expect(click).toHaveBeenCalledOnce();
    expect(URL.createObjectURL).toHaveBeenCalledOnce();
  });

  it("hands a very large download to the browser instead of buffering it", () => {
    const fetchSpy = vi.fn();
    vi.stubGlobal("fetch", fetchSpy);
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
    const store = useTransferStore();
    store.download(
      target,
      "/srv/big.iso",
      "big.iso",
      BUFFERED_DOWNLOAD_LIMIT + 1,
    );

    const [t] = store.forConnection("c1");
    expect(t!.handedOff).toBe(true);
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it("cancels and forgets a connection's transfers when it disconnects", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(
        (_url: string, init?: RequestInit) =>
          new Promise((_resolve, reject) =>
            init?.signal?.addEventListener("abort", () =>
              reject(new DOMException("aborted", "AbortError")),
            ),
          ),
      ),
    );
    const store = useTransferStore();
    store.download(target, "/srv/a.bin", "a.bin", 10);
    await flushPromises();
    expect(store.running).toBe(1);

    cleanupConnection("c1");
    await flushPromises();
    expect(store.forConnection("c1")).toHaveLength(0);
    expect(store.running).toBe(0);
  });
});

describe("picked folders", () => {
  it("lists every folder on the way to each file", () => {
    const file = (rel: string) => {
      const f = new File(["x"], rel.split("/").pop()!);
      Object.defineProperty(f, "webkitRelativePath", { value: rel });
      return f;
    };
    const tree = fromPicked([file("photos/2024/a.jpg"), file("photos/b.jpg")]);
    expect(tree.dirs).toEqual(["photos", "photos/2024"]);
    expect(tree.files.map((f) => f.relativeDir)).toEqual([
      "photos/2024",
      "photos",
    ]);
  });

  it("refuses a folder with too many entries", () => {
    const many = Array.from(
      { length: MAX_FOLDER_ENTRIES + 1 },
      (_, i) => new File([""], `f${i}`),
    );
    expect(() => fromPicked(many)).toThrow(FolderTooLargeError);
  });
});
