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

  it("writes binary cells as dialect byte literals", () => {
    const cols = [
      { key: "blob", dataType: "bytea" },
      { key: "user_id", dataType: "binary(16)" },
      { key: "note", dataType: "text" },
    ];
    const row = {
      blob: "0x00ff",
      user_id: "0102030405060708090a0b0c0d0e0f10",
      note: "0x00",
    };
    expect(toSQLInsert(["t"], "double", cols.slice(0, 1), [row])).toBe(
      'INSERT INTO "t" ("blob") VALUES (\'\\x00ff\'::bytea);',
    );
    expect(
      toSQLInsert(
        ["t"],
        "backtick",
        [{ key: "blob", dataType: "longblob" }, cols[2]],
        [{ blob: "hi", note: "0x00" }],
      ),
    ).toBe("INSERT INTO `t` (`blob`, `note`) VALUES (X'6869', '0x00');");
    expect(
      toSQLInsert(
        ["t"],
        "backtick",
        [cols[1]],
        [{ user_id: "01020304-0506-0708-090a-0b0c0d0e0f10" }],
      ),
    ).toBe(
      "INSERT INTO `t` (`user_id`) VALUES (X'0102030405060708090a0b0c0d0e0f10');",
    );
  });

  it("never writes a redacted mask into a copied INSERT", () => {
    expect(
      toSQLInsert(
        ["t"],
        "double",
        ["id", { key: "api_token", redacted: true }],
        [{ id: 1, api_token: "***" }],
      ),
    ).toBe(
      'INSERT INTO "t" ("id", "api_token") VALUES (1, NULL /* redacted */);',
    );
  });

  it("keeps numeric strings as quoted literals so exact digits survive", () => {
    expect(
      toSQLInsert(["t"], "double", ["n"], [{ n: "9007199254740993" }]),
    ).toBe('INSERT INTO "t" ("n") VALUES (\'9007199254740993\');');
  });
});
