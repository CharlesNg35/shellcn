import { describe, expect, it } from "vitest";
import { naturalCompare } from "./naturalCompare";

describe("naturalCompare", () => {
  it("orders numbers by value and folds case, with a stable tie-break", () => {
    expect(["item10", "Item2", "item2", "item1"].sort(naturalCompare)).toEqual([
      "item1",
      "Item2",
      "item2",
      "item10",
    ]);
    expect(naturalCompare("a", "a")).toBe(0);
  });
});
