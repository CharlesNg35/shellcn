import { describe, expect, it } from "vitest";
import { FilterOp } from "@/types/projection";
import { markRanges, type TextMatcher } from "@/lib/textMatch";
import { cellMatcher } from "./cellMatch";

function marks(text: string, m: TextMatcher | null): string[] {
  return markRanges([{ text }], m ? m(text) : [])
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

  it("folds case as a database does and marks whole original characters", () => {
    expect(
      marks("Straße and STRASSE", cellMatcher("strasse", [])("a")),
    ).toEqual(["Straße", "STRASSE"]);
    expect(marks("STRAẞE", cellMatcher("straße", [])("a"))).toEqual(["STRAẞE"]);
    expect(
      marks("İstanbul, ISTANBUL", cellMatcher("istanbul", [])("a")),
    ).toEqual(["İstanbul", "ISTANBUL"]);
    expect(marks("ÉCOLE", cellMatcher("école", [])("a"))).toEqual(["ÉCOLE"]);
    // A term that ends inside a character's fold marks the whole character.
    expect(marks("Maß", cellMatcher("mas", [])("a"))).toEqual(["Maß"]);
    expect(marks("a😀b 😀B", cellMatcher("😀b", [])("a"))).toEqual([
      "😀b",
      "😀B",
    ]);
    const eq = cellMatcher("", [
      { field: "c", op: FilterOp.Eq, value: "straße" },
    ]);
    expect(marks("STRASSE", eq("c"))).toEqual(["STRASSE"]);
    expect(marks("STRASSEN", eq("c"))).toEqual([]);
  });
});
