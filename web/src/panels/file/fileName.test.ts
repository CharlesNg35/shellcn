import { describe, expect, it } from "vitest";
import { copyName, nameProblem, stemRange } from "./fileName";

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

describe("copyName", () => {
  it("numbers the stem and keeps the extension", () => {
    expect(copyName("report.pdf", 2)).toBe("report (2).pdf");
    expect(copyName("backup.tar.gz", 2)).toBe("backup (2).tar.gz");
    expect(copyName(".env", 3)).toBe(".env (3)");
    expect(copyName("Makefile", 2)).toBe("Makefile (2)");
    expect(copyName("a.b.c", 2)).toBe("a.b (2).c");
  });
});
