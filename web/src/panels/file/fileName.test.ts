import { describe, expect, it } from "vitest";
import { nameProblem, stemRange } from "./fileName";

describe("nameProblem", () => {
  it("accepts an ordinary new name", () => {
    expect(nameProblem("report.pdf", ["a.txt"])).toBe("");
  });

  it("refuses separators, reserved names, long names and names in use", () => {
    expect(nameProblem("a/b", [])).toMatch("/");
    expect(nameProblem("..", [])).toMatch("reserved");
    expect(nameProblem("x".repeat(256), [])).toMatch("255");
    expect(nameProblem(" a.txt ", ["a.txt"])).toMatch("already exists");
  });
});

describe("stemRange", () => {
  it("selects the stem of a file and all of a folder or dotfile", () => {
    expect(stemRange("photo.tar.gz", false)).toEqual([0, 9]);
    expect(stemRange("photo.d", true)).toEqual([0, 7]);
    expect(stemRange(".bashrc", false)).toEqual([0, 7]);
  });
});
