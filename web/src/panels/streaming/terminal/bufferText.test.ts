import { describe, expect, it } from "vitest";
import type { Terminal } from "@xterm/xterm";
import { bufferLines, terminalTranscript } from "./bufferText";

function terminal(rows: Array<{ text: string; wrapped?: boolean }>) {
  return {
    buffer: {
      active: {
        length: rows.length,
        getLine: (i: number) =>
          rows[i] && {
            isWrapped: rows[i].wrapped ?? false,
            translateToString: (trim: boolean) =>
              trim ? rows[i].text.trimEnd() : rows[i].text,
          },
      },
    },
  } as unknown as Terminal;
}

describe("terminal buffer text", () => {
  it("joins soft-wrapped rows and keeps spaces at the wrap point", () => {
    const t = terminal([
      { text: "$ echo one   " },
      { text: "two words ", wrapped: true },
      { text: "next   " },
    ]);
    expect(bufferLines(t)).toEqual(["$ echo one   two words", "next"]);
  });

  it("saves the scrollback without trailing blank rows", () => {
    const t = terminal([
      { text: "a" },
      { text: "b" },
      { text: "" },
      { text: "" },
    ]);
    expect(terminalTranscript(t)).toBe("a\nb\n");
    expect(terminalTranscript(terminal([{ text: "" }]))).toBe("");
  });
});
