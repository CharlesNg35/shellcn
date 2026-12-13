import { beforeEach, describe, expect, it } from "vitest";
import { nextTick, ref } from "vue";
import type { FileEntry } from "@/types/projection";
import { useFileColumns } from "./useFileColumns";

beforeEach(() => localStorage.clear());

const plain: FileEntry[] = [{ name: "a", path: "/a", isDir: false, size: 1 }];
const owned: FileEntry[] = [
  { ...plain[0]!, mode: "-rw-r--r--", owner: "root" },
];

describe("useFileColumns", () => {
  it("shows mode and owner only when entries carry them, and drops columns when narrow", () => {
    const entries = ref(plain);
    const width = ref(1600);
    const c = useFileColumns(entries, width);
    const keys = () => c.columns.value.map((col) => col.key);
    expect(keys()).toEqual(["name", "kind", "modified", "size"]);
    entries.value = owned;
    expect(keys()).toEqual([
      "name",
      "kind",
      "mode",
      "owner",
      "modified",
      "size",
    ]);
    // Owner, then permissions, then kind give way until the rest fit.
    width.value = 700;
    expect(keys()).toEqual(["name", "kind", "modified", "size"]);
    width.value = 580;
    expect(keys()).toEqual(["name", "modified", "size"]);
  });

  it("narrows the name so Size stays inside a pane too narrow for both at full width", () => {
    const c = useFileColumns(ref(owned), ref(380));
    expect(c.columns.value.map((col) => col.key)).toEqual(["name", "size"]);
    const [name, size] = c.columns.value;
    expect(name!.width + size!.width).toBe(380 - 16);
    expect(c.template.value).toBe("minmax(280px, 1fr) 84px");
  });

  it("resizes within a minimum, reorders, remembers both, and resets", async () => {
    const c = useFileColumns(ref(plain), ref(1600));
    c.resize("name", 20);
    c.move("size", "kind");
    expect(c.columns.value.map((col) => col.key)).toEqual([
      "name",
      "size",
      "kind",
      "modified",
    ]);
    expect(c.template.value.startsWith("minmax(140px, 1fr) 84px")).toBe(true);

    await nextTick();
    const again = useFileColumns(ref(plain), ref(1600));
    expect(again.columns.value[1]!.key).toBe("size");
    again.reset();
    expect(again.columns.value.map((col) => col.key)).toEqual([
      "name",
      "kind",
      "modified",
      "size",
    ]);
  });
});
