import { describe, expect, it } from "vitest";
import {
  buildConnectionTree,
  collectLayout,
  flattenRows,
  moveRow,
} from "./connectionRows";
import type { ConnectionFolder, ConnectionSummary } from "@/types/projection";

const conn = (
  id: string,
  sortOrder: number,
  folderId?: string,
): ConnectionSummary => ({
  id,
  name: id,
  protocol: "ssh",
  transport: "direct",
  sortOrder,
  folderId,
});

const folders: ConnectionFolder[] = [
  { id: "f", name: "Folder", color: "blue", sortOrder: 1 },
];

const all = [conn("a", 0), conn("b", 2), conn("x", 0, "f"), conn("y", 1, "f")];
const noFilter = { query: "", activeOnly: false, isConnected: () => false };

function tree() {
  return buildConnectionTree(all, folders, noFilter);
}

describe("connectionRows", () => {
  it("flattens expanded folders with their children indented", () => {
    const rows = flattenRows(tree(), () => true);
    expect(rows.map((r) => `${r.key}:${r.depth}`)).toEqual([
      "c:a:0",
      "f:f:0",
      "c:x:1",
      "c:y:1",
      "c:b:0",
    ]);
  });

  it("hides folder children when collapsed and in the rail", () => {
    expect(flattenRows(tree(), () => false).map((r) => r.key)).toEqual([
      "c:a",
      "f:f",
      "c:b",
    ]);
    expect(flattenRows(tree(), () => true, true).map((r) => r.key)).toEqual([
      "c:a",
      "f:f",
      "c:b",
    ]);
  });

  it("matches every search term against name, protocol and extra text", () => {
    const found = buildConnectionTree(all, folders, {
      ...noFilter,
      query: "ssh Y",
    });
    expect(flattenRows(found, () => true).map((r) => r.key)).toEqual([
      "f:f",
      "c:y",
    ]);
    const none = buildConnectionTree(all, folders, {
      ...noFilter,
      query: "prod",
      searchText: (c) => (c.id === "b" ? "b prod" : c.id),
    });
    expect(flattenRows(none, () => true).map((r) => r.key)).toEqual(["c:b"]);
  });

  it("moves a connection out of a folder to the root", () => {
    const t = tree();
    const rows = flattenRows(t, () => true);
    const next = moveRow(t, rows, 3, 4);
    const layout = collectLayout(next);
    expect(layout.items).toEqual(
      expect.arrayContaining([
        { connectionId: "y", sortOrder: 3 },
        { connectionId: "x", folderId: "f", sortOrder: 0 },
      ]),
    );
  });

  it("drops a connection after an expanded folder header into the folder", () => {
    const t = tree();
    const rows = flattenRows(t, () => true);
    const next = moveRow(t, rows, 4, 2);
    expect(collectLayout(next).items).toEqual(
      expect.arrayContaining([
        { connectionId: "b", folderId: "f", sortOrder: 0 },
        { connectionId: "x", folderId: "f", sortOrder: 1 },
      ]),
    );
  });

  it("keeps a collapsed folder's children when moving the folder", () => {
    const t = tree();
    const rows = flattenRows(t, () => false);
    const next = moveRow(t, rows, 1, 2);
    const layout = collectLayout(next);
    expect(layout.folders).toEqual([
      { folderId: "f", parentId: undefined, sortOrder: 2 },
    ]);
    expect(layout.items.filter((i) => i.folderId === "f")).toHaveLength(2);
  });

  it("never nests a folder inside another folder block", () => {
    const t = tree();
    const rows = flattenRows(t, () => true);
    const folderAt = rows.findIndex((r) => r.key === "f:f");
    const next = moveRow(t, rows, folderAt, 0);
    expect(collectLayout(next).folders[0]?.sortOrder).toBe(0);
  });
});
