import type { ITheme } from "@xterm/xterm";
import type { ISearchOptions } from "@xterm/addon-search";

type SearchDecorations = NonNullable<ISearchOptions["decorations"]>;

export const TERMINAL_FONT_FAMILY = [
  '"JetBrains Mono"',
  '"Cascadia Mono"',
  '"Cascadia Code"',
  '"SF Mono"',
  "Menlo",
  "Monaco",
  "Consolas",
  '"Ubuntu Mono"',
  '"DejaVu Sans Mono"',
  '"Liberation Mono"',
  '"Noto Sans Mono"',
  '"ShellCN Powerline Symbols"',
  "monospace",
  '"Apple Color Emoji"',
  '"Segoe UI Emoji"',
  '"Noto Color Emoji"',
].join(", ");

export function terminalFontFamily(custom?: string): string {
  const family = custom?.trim();
  if (!family) return TERMINAL_FONT_FAMILY;
  const quoted =
    /[\s]/.test(family) && !/["',]/.test(family) ? `"${family}"` : family;
  return `${quoted}, ${TERMINAL_FONT_FAMILY}`;
}

// Every ANSI text colour clears WCAG AA (4.5:1) on its theme's background, so
// coloured output stays readable; only the background-like slots are exempt.
export const darkTerminalTheme: ITheme = {
  background: "#020617",
  foreground: "#e2e8f0",
  cursor: "#93c5fd",
  cursorAccent: "#020617",
  selectionBackground: "#1d4ed866",
  black: "#020617",
  red: "#ef4444",
  green: "#22c55e",
  yellow: "#eab308",
  blue: "#3b82f6",
  magenta: "#a855f7",
  cyan: "#06b6d4",
  white: "#e2e8f0",
  brightBlack: "#7c8ba1",
  brightRed: "#f87171",
  brightGreen: "#4ade80",
  brightYellow: "#facc15",
  brightBlue: "#60a5fa",
  brightMagenta: "#c084fc",
  brightCyan: "#22d3ee",
  brightWhite: "#f8fafc",
};

export const lightTerminalTheme: ITheme = {
  background: "#ffffff",
  foreground: "#334155",
  cursor: "#2563eb",
  cursorAccent: "#ffffff",
  selectionBackground: "#bfdbfe",
  black: "#0f172a",
  red: "#dc2626",
  green: "#15803d",
  yellow: "#a16207",
  blue: "#2563eb",
  magenta: "#9333ea",
  cyan: "#0e7490",
  white: "#f8fafc",
  brightBlack: "#64748b",
  brightRed: "#b91c1c",
  brightGreen: "#166534",
  brightYellow: "#b45309",
  brightBlue: "#1d4ed8",
  brightMagenta: "#7e22ce",
  brightCyan: "#155e75",
  brightWhite: "#ffffff",
};

export function terminalTheme(dark: boolean): ITheme {
  return { ...(dark ? darkTerminalTheme : lightTerminalTheme) };
}

export function searchDecorations(dark: boolean): SearchDecorations {
  return dark
    ? {
        matchBackground: "#1e3a8a",
        matchBorder: "#3b82f6",
        matchOverviewRuler: "#3b82f6",
        activeMatchBackground: "#b45309",
        activeMatchBorder: "#f59e0b",
        activeMatchColorOverviewRuler: "#f59e0b",
      }
    : {
        matchBackground: "#bfdbfe",
        matchBorder: "#60a5fa",
        matchOverviewRuler: "#2563eb",
        activeMatchBackground: "#fcd34d",
        activeMatchBorder: "#d97706",
        activeMatchColorOverviewRuler: "#d97706",
      };
}
