import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { ApiError } from "@/api/client";
import { TransferState } from "./types";
import { useTransferStore } from "./useTransferStore";

const existing = new Set(["/srv/report.pdf", "/srv/report (2).pdf"]);
const sent: string[] = [];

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
      const name = files[0]!.name;
      sent.push(name);
      if (!params.overwrite && existing.has(`${params.path}/${name}`))
        throw new ApiError(409, `${name} already exists`);
      return {};
    },
  ),
}));

const target = {
  connectionId: "c1",
  routeId: "t.files.upload",
  ctx: {},
  baseParams: {},
  pathParam: "path",
  fieldName: "files",
};

beforeEach(() => {
  setActivePinia(createPinia());
  sent.length = 0;
});

describe("keep both", () => {
  it("lands a conflicting upload under the first free numbered name", async () => {
    const store = useTransferStore();
    store.upload(target, "/srv", [new File(["x"], "report.pdf")]);
    await flushPromises();
    const [t] = store.forConnection("c1");
    expect(t!.state).toBe(TransferState.Conflict);

    store.keepBoth(t!.id);
    await flushPromises();

    expect(t!.state).toBe(TransferState.Done);
    expect(t!.name).toBe("report (3).pdf");
    expect(sent).toEqual(["report.pdf", "report (2).pdf", "report (3).pdf"]);
  });

  it("keeps every conflict of a connection at once", async () => {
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
