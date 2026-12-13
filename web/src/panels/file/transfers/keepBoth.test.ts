import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { ApiError } from "@/api/client";
import { TransferState, type UploadTarget } from "./types";
import { useTransferStore } from "./useTransferStore";

const sent: Record<string, string>[] = [];
let answer: (name: string, params: Record<string, string>) => unknown;

vi.mock("@/api/dataSource", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/dataSource")>()),
  uploadFiles: vi.fn(
    async (
      _c: string,
      _r: string,
      _ctx: unknown,
      files: File[],
      params: Record<string, string>,
    ) => {
      sent.push({ name: files[0]!.name, ...params });
      return answer(files[0]!.name, params);
    },
  ),
}));

const target: UploadTarget = {
  connectionId: "c1",
  routeId: "t.files.upload",
  ctx: {},
  baseParams: {},
  pathParam: "path",
  fieldName: "files",
  keepBoth: "exclusive",
};

// The server picks the copy's name; the client never retries.
function server(taken: Set<string>) {
  return (name: string, params: Record<string, string>) => {
    if (params.keep_both)
      return { ok: true, names: [name.replace(/\.pdf$/, " (3).pdf")] };
    if (!params.overwrite && taken.has(name))
      throw new ApiError(409, `${name} already exists`);
    return { ok: true };
  };
}

beforeEach(() => {
  setActivePinia(createPinia());
  sent.length = 0;
  answer = server(new Set(["report.pdf"]));
});

describe("keep both", () => {
  it("asks the server once and shows the name it used", async () => {
    const store = useTransferStore();
    store.upload(target, "/srv", [new File(["x"], "report.pdf")]);
    await flushPromises();
    const [t] = store.forConnection("c1");
    expect(t!.state).toBe(TransferState.Conflict);
    expect(t!.keepBoth).toBe("exclusive");

    store.keepBoth(t!.id);
    await flushPromises();

    expect(t!.state).toBe(TransferState.Done);
    expect(t!.name).toBe("report (3).pdf");
    expect(sent.map((s) => [s.name, s.keep_both])).toEqual([
      ["report.pdf", undefined],
      ["report.pdf", "1"],
    ]);
  });

  it("fails rather than retries when the server still refuses", async () => {
    answer = () => {
      throw new ApiError(409, "report.pdf is locked by another client");
    };
    const store = useTransferStore();
    store.upload(target, "/srv", [new File(["x"], "report.pdf")]);
    await flushPromises();
    const [t] = store.forConnection("c1");
    store.keepBoth(t!.id);
    await flushPromises();
    expect(t!.state).toBe(TransferState.Failed);
    expect(sent).toHaveLength(2);
  });

  it("is not offered where the upload route cannot keep both", async () => {
    const store = useTransferStore();
    store.upload({ ...target, keepBoth: undefined }, "/srv", [
      new File(["x"], "report.pdf"),
    ]);
    await flushPromises();
    const [t] = store.forConnection("c1");
    store.keepBoth(t!.id);
    await flushPromises();
    expect(t!.state).toBe(TransferState.Conflict);
    expect(sent).toHaveLength(1);
  });

  it("keeps every conflict of a connection at once", async () => {
    answer = server(new Set(["report.pdf", "new.txt"]));
    const store = useTransferStore();
    store.upload(target, "/srv", [
      new File(["x"], "report.pdf"),
      new File(["y"], "new.txt"),
    ]);
    await flushPromises();
    store.keepBothAll("c1");
    await flushPromises();
    expect(store.forConnection("c1").map((t) => [t.name, t.state])).toEqual([
      ["report (3).pdf", TransferState.Done],
      ["new.txt", TransferState.Done],
    ]);
  });
});
