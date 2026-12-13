import { describe, expect, it } from "vitest";
import { dropStatement } from "./sqlTables";

describe("sql table teardown", () => {
  it("quotes unusual names and drops children first", () => {
    expect(dropStatement("postgres", ["parent", 'Q3 "Final" ✓'])).toBe(
      'DROP TABLE IF EXISTS "Q3 ""Final"" ✓", "parent" CASCADE',
    );
    expect(dropStatement("mysql", ["a`b", "c"])).toBe(
      "DROP TABLE IF EXISTS `c`, `a``b`",
    );
  });
});
