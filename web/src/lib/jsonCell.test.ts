import { describe, expect, it } from "vitest";
import { toCSV, toJSON } from "@/panels/shared/exportData";
import { cellText, cellTitle } from "@/panels/query/queryResults";
import {
  toJSONText,
  toSQLInsert,
  toTSV,
} from "@/panels/table/selection/copyFormats";
import { compareCells } from "./compareCells";
import {
  cellJson,
  compactJsonText,
  isJsonCell,
  jsonCell,
  jsonTextError,
  prettyJsonText,
  structuredCell,
} from "./jsonCell";

const doc = `{ "big": 9223372036854775809, "huge": 1e400,
  "s": "a \\" b", "n": null, "list": [null, {"x": null}] }`;
const compact =
  '{"big":9223372036854775809,"huge":1e400,"s":"a \\" b","n":null,"list":[null,{"x":null}]}';

describe("jsonCell", () => {
  it("knows the wire marker and nothing else", () => {
    expect(isJsonCell(jsonCell("null"))).toBe(true);
    expect(isJsonCell({ $json: "1", x: 1 })).toBe(false);
    expect(isJsonCell({ $json: 1 })).toBe(false);
    expect(isJsonCell(null)).toBe(false);
    expect(isJsonCell(["$json"])).toBe(false);
  });

  it("compacts and indents without changing a number, escape or key", () => {
    expect(compactJsonText(doc)).toBe(compact);
    const pretty = prettyJsonText(doc);
    expect(pretty).toContain('"big": 9223372036854775809');
    expect(pretty).toContain('"huge": 1e400');
    expect(pretty).toContain('"list": [\n    null,');
    expect(compactJsonText(pretty)).toBe(compact);
  });

  it("keeps a document with duplicate keys as written", () => {
    const dup = '{"a": 1, "a": 2}';
    expect(prettyJsonText(dup)).toBe(dup);
    expect(structuredCell(jsonCell(dup))).toBe(dup);
    expect(jsonTextError(dup)).toBeNull();
    expect(jsonTextError("{nope")).toBeTruthy();
  });

  it("writes the exact text wherever a cell becomes text", () => {
    const cell = jsonCell(doc);
    expect(cellJson(cell)).toBe(compact);
    expect(cellText(cell)).toBe(compact);
    expect(cellTitle(cell)).toContain('"big": 9223372036854775809');
    expect(cellText(jsonCell("null"))).toBe("null");
    expect(cellText(null)).toBe("NULL");
    expect(toTSV(["d"], [{ d: cell }])).toBe(compact);
    expect(
      toSQLInsert(["t"], "double", ["d"], [{ d: jsonCell('{"n": 1e400}') }]),
    ).toContain(`'{"n":1e400}'`);
  });

  it("exports documents inline with every digit", () => {
    const rows = [
      [1, jsonCell(doc)],
      [2, jsonCell("null")],
      [3, null],
    ];
    expect(toCSV(["id", "d"], rows)).toBe(
      `id,d\r\n1,"${compact.replace(/"/g, '""')}"\r\n2,null\r\n3,`,
    );
    const json = toJSON(["id", "d"], rows);
    expect(json).toContain('"big": 9223372036854775809');
    expect(json).toContain('"huge": 1e400');
    expect(json).toContain('"id": 3,\n    "d": null');
    expect(toJSONText(["d"], [{ d: jsonCell(doc) }])).toContain(
      '"big": 9223372036854775809',
    );
  });

  it("sorts documents by their text, after SQL NULL", () => {
    expect(compareCells(null, jsonCell("null"))).toBeLessThan(0);
    expect(compareCells(jsonCell('{"a":1}'), jsonCell('{"b":1}'))).toBeLessThan(
      0,
    );
  });
});
