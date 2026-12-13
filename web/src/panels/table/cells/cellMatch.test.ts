import { describe, expect, it } from "vitest";
import { FilterOp } from "@/types/projection";
import { highlight } from "@/lib/textMatch";
import { cellMatcher } from "./cellMatch";

function marks(text: string, re: RegExp | null): string[] {
  return highlight([{ text }], re)
    .filter((p) => p.match)
    .map((p) => p.text);
}

describe("cellMatcher", () => {
  it("matches nothing without a search or text filter", () => {
    const m = cellMatcher("  ", [
      { field: "cpu", op: FilterOp.Gt, value: "2" },
    ]);
    expect(m("name")).toBeNull();
    expect(m("cpu")).toBeNull();
  });

  it("marks the search term in every column, ignoring case and regex syntax", () => {
    const m = cellMatcher("a.b", []);
    expect(marks("A.B and axb", m("name"))).toEqual(["A.B"]);
    expect(m("other")).not.toBeNull();
  });

  it("marks a column filter only in its own column, anchored as its op says", () => {
    const m = cellMatcher("", [
      { field: "name", op: FilterOp.Starts, value: "us" },
      { field: "email", op: FilterOp.Contains, value: "example" },
      { field: "state", op: FilterOp.Eq, value: "up" },
      { field: "host", op: FilterOp.Ends, value: ".test" },
      { field: "note", op: FilterOp.NotContains, value: "x" },
    ]);
    expect(marks("user us", m("name"))).toEqual(["us"]);
    expect(marks("a@example.test", m("email"))).toEqual(["example"]);
    expect(marks("up", m("state"))).toEqual(["up"]);
    expect(marks("upgrade", m("state"))).toEqual([]);
    expect(marks("db.test.test", m("host"))).toEqual([".test"]);
    expect(m("note")).toBeNull();
    expect(m("other")).toBeNull();
  });

  it("combines the search with a column's own filter", () => {
    const m = cellMatcher("ali", [
      { field: "name", op: FilterOp.Contains, value: "ce" },
    ]);
    expect(marks("alice", m("name"))).toEqual(["ali", "ce"]);
    expect(marks("alice", m("city"))).toEqual(["ali"]);
  });
});
