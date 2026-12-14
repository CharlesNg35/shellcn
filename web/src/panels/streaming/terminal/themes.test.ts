import { describe, expect, it } from "vitest";
import type { ITheme } from "@xterm/xterm";
import {
  darkTerminalTheme,
  lightTerminalTheme,
  terminalFontFamily,
} from "./themes";

function luminance(hex: string): number {
  const channel = (i: number) => {
    const c = parseInt(hex.slice(1 + i * 2, 3 + i * 2), 16) / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * channel(0) + 0.7152 * channel(1) + 0.0722 * channel(2);
}

function contrast(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

const TEXT: (keyof ITheme)[] = [
  "foreground",
  "red",
  "green",
  "yellow",
  "blue",
  "magenta",
  "cyan",
  "brightBlack",
  "brightRed",
  "brightGreen",
  "brightYellow",
  "brightBlue",
  "brightMagenta",
  "brightCyan",
];

describe("terminal themes", () => {
  it.each([
    ["dark", darkTerminalTheme, [...TEXT, "white", "brightWhite"]],
    ["light", lightTerminalTheme, [...TEXT, "black"]],
  ] as const)("%s text colours meet WCAG AA", (_, theme, keys) => {
    const weak = keys
      .map((k) => [k, contrast(theme[k] as string, theme.background!)] as const)
      .filter(([, ratio]) => ratio < 4.5);
    expect(weak).toEqual([]);
  });
});

describe("terminalFontFamily", () => {
  it.each([undefined, "Fira Code"])(
    "keeps the Powerline fallback ahead of the generic family (custom %s)",
    (custom) => {
      const stack = terminalFontFamily(custom)
        .split(",")
        .map((f) => f.trim());
      const symbols = stack.indexOf('"ShellCN Powerline Symbols"');
      expect(symbols).toBeGreaterThan(0);
      expect(symbols).toBeLessThan(stack.indexOf("monospace"));
    },
  );
});
