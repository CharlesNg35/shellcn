import { describe, expect, it } from "vitest";
import { looksLikeFormula, toCSV, toJSON } from "./exportData";

describe("exportData", () => {
  it("escapes CSV fields with commas, quotes, and newlines", () => {
    const csv = toCSV(
      ["id", "note"],
      [
        [1, "plain"],
        [2, 'has "quote", comma'],
        [3, "line\nbreak"],
      ],
    );
    const lines = csv.split("\r\n");
    expect(lines[0]).toBe("id,note");
    expect(lines[1]).toBe("1,plain");
    expect(lines[2]).toBe('2,"has ""quote"", comma"');
    expect(lines[3]).toBe('3,"line\nbreak"');
  });

  it("renders objects and nulls predictably in CSV", () => {
    const csv = toCSV(["a", "b"], [[null, { x: 1 }]]);
    expect(csv.split("\r\n")[1]).toBe(',"{""x"":1}"');
  });

  it("neutralizes cells a spreadsheet would run as a formula", () => {
    const csv = toCSV(
      ["v"],
      [
        ['=HYPERLINK("http://x")'],
        ["+1+1"],
        ["-2+3"],
        ["@SUM(A1)"],
        ["\tcmd"],
        ["\r=1"],
        ["\t-5"],
        ["\r+1"],
        [-5],
        ["-5"],
        ["3.5"],
        ["-1.5e3"],
        ["-.5"],
        ["+5."],
        ["a=b"],
      ],
    );
    expect(csv.split("\r\n").slice(1)).toEqual([
      `"'=HYPERLINK(""http://x"")"`,
      `"'+1+1"`,
      `"'-2+3"`,
      `"'@SUM(A1)"`,
      `"'\tcmd"`,
      `"'\r=1"`,
      `"'\t-5"`,
      `"'\r+1"`,
      "-5",
      "-5",
      "3.5",
      "-1.5e3",
      "-.5",
      "+5.",
      "a=b",
    ]);
  });

  it("maps matrix rows to keyed JSON objects", () => {
    const json = JSON.parse(toJSON(["id", "name"], [[1, "alice"]]));
    expect(json).toEqual([{ id: 1, name: "alice" }]);
  });

  it("guards formulas behind whitespace, NBSP or a full-width sign, as the server does", () => {
    for (const s of [
      "=1+1",
      " =1",
      "\u00a0=1",
      "\uFF1D1",
      "\t=1",
      "@SUM",
      " -5",
    ])
      expect(looksLikeFormula(s), JSON.stringify(s)).toBe(true);
    for (const s of ["-1", "+1", "1e5", "plain", ""])
      expect(looksLikeFormula(s), JSON.stringify(s)).toBe(false);
  });
});
