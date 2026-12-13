import { describe, expect, it } from "vitest";
import { nextSort } from "./nextSort";

type Key = { field: string; desc: boolean };
const step = (keys: Key[], field: string, multi = false) =>
  nextSort(
    keys,
    (k) => k.field === field,
    (desc) => ({ field, desc }),
    multi,
  );

describe("nextSort", () => {
  it("cycles one column ascending, descending, then unsorted", () => {
    const a = step([], "id");
    expect(a).toEqual([{ field: "id", desc: false }]);
    const b = step(a, "id");
    expect(b).toEqual([{ field: "id", desc: true }]);
    expect(step(b, "id")).toEqual([]);
  });

  it("replaces the sort without multi", () => {
    expect(step([{ field: "id", desc: true }], "name")).toEqual([
      { field: "name", desc: false },
    ]);
  });

  it("adds, flips and drops a column in place with multi", () => {
    let keys = step([{ field: "country", desc: false }], "id", true);
    expect(keys.map((k) => k.field)).toEqual(["country", "id"]);
    keys = step(keys, "country", true);
    expect(keys).toEqual([
      { field: "country", desc: true },
      { field: "id", desc: false },
    ]);
    keys = step(keys, "country", true);
    expect(keys).toEqual([{ field: "id", desc: false }]);
  });
});
