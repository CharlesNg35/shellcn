import { describe, expect, it } from "vitest";
import { toJSONText, toSQLInsert, toTSV } from "./copyFormats";

const rows = [
  { id: 1, name: "a\tb", meta: { x: 1 }, gone: null },
  { id: 2, name: "it's", meta: [1, 2], gone: undefined },
];

describe("copyFormats", () => {
  it("renders TSV with raw values and flattens tabs and newlines", () => {
    expect(toTSV(["id", "name", "meta", "gone"], rows)).toBe(
      '1\ta b\t{"x":1}\t\n2\tit\'s\t[1,2]\t',
    );
    expect(toTSV(["id"], rows, true)).toBe("id\n1\n2");
  });

  it("renders one JSON object for a single row and an array otherwise", () => {
    expect(JSON.parse(toJSONText(["id"], rows.slice(0, 1)))).toEqual({
      id: 1,
    });
    expect(JSON.parse(toJSONText(["id", "gone"], rows))).toEqual([
      { id: 1, gone: null },
      { id: 2, gone: null },
    ]);
  });

  it("quotes identifiers and literals per dialect", () => {
    expect(
      toSQLInsert(["public", 'we"ird'], "double", ["id", "name", "gone"], rows),
    ).toBe(
      'INSERT INTO "public"."we""ird" ("id", "name", "gone") VALUES (1, \'a\tb\', NULL);\n' +
        'INSERT INTO "public"."we""ird" ("id", "name", "gone") VALUES (2, \'it\'\'s\', NULL);',
    );
    expect(
      toSQLInsert(
        ["db", "t"],
        "backtick",
        ["v", "ok"],
        [{ v: "a\\b", ok: true }],
      ),
    ).toBe("INSERT INTO `db`.`t` (`v`, `ok`) VALUES ('a\\\\b', TRUE);");
  });

  it("keeps numeric strings as quoted literals so exact digits survive", () => {
    expect(
      toSQLInsert(["t"], "double", ["n"], [{ n: "9007199254740993" }]),
    ).toBe('INSERT INTO "t" ("n") VALUES (\'9007199254740993\');');
  });
});
