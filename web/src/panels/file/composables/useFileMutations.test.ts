import { describe, it, expect, vi, beforeEach } from "vitest";
import { ref } from "vue";
import type { FileEntry } from "@/types/projection";
import { useFileMutations } from "./useFileMutations";
import type { FileFeedback } from "./useFileFeedback";
import type { FileRoutes } from "./useFileRoutes";

const runAction = vi.fn();
vi.mock("@/api/dataSource", () => ({
  runAction: (...args: unknown[]) => runAction(...args),
}));

function setup(cwd: string) {
  const errors: unknown[] = [];
  const feedback = {
    run: async (_op: string, fn: () => Promise<unknown>) => {
      try {
        await fn();
        return true;
      } catch (e) {
        errors.push(e);
        return false;
      }
    },
    notifySuccess: vi.fn(),
  } as unknown as FileFeedback;
  const routes = {
    remove: ref("t.files.delete"),
    ctx: ref({}),
    params: (path: string) => ({ path }),
  } as unknown as FileRoutes;
  const mutations = useFileMutations({
    connectionId: () => "c1",
    routes,
    feedback,
    cwd: () => cwd,
    refresh: async () => {},
  });
  return { mutations, errors };
}

const dir = (path: string): FileEntry => ({
  name: path.split("/").pop() ?? "",
  path,
  isDir: true,
});

describe("useFileMutations delete guard", () => {
  beforeEach(() => runAction.mockReset().mockResolvedValue({ ok: true }));

  it.each(["", " ", ".", "~", "/", "/srv/data", "/srv/data/", "/srv"])(
    "never sends a delete for %j",
    async (path) => {
      const { mutations, errors } = setup("/srv/data");
      expect(await mutations.remove(dir(path))).toBe(false);
      expect(runAction).not.toHaveBeenCalled();
      expect(String(errors[0])).toMatch(/can't delete/i);
    },
  );

  it("still deletes an entry inside the current folder", async () => {
    const { mutations } = setup("/srv/data");
    expect(await mutations.remove(dir("/srv/data/old"))).toBe(true);
    expect(runAction).toHaveBeenCalledOnce();
  });

  it("reports a refused entry in a bulk delete without sending it", async () => {
    const { mutations } = setup("/srv/data");
    const result = await mutations.removeMany([
      dir("/srv/data"),
      dir("/srv/data/old"),
    ]);
    expect(result?.deleted).toBe(1);
    expect(result?.failed[0].message).toMatch(/can't delete/i);
    expect(runAction).toHaveBeenCalledOnce();
  });
});
