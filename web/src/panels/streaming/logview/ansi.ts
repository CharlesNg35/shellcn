import Anser from "anser";

export interface AnsiSegment {
  text: string;
  // Theme-aware classes for the 16 named colors.
  fgClass?: string;
  bgClass?: string;
  // Exact colors for the 256-color palette and true color.
  fg?: string;
  bg?: string;
  bold?: boolean;
  dim?: boolean;
  italic?: boolean;
  underline?: boolean;
}

// eslint-disable-next-line no-control-regex
const ESCAPE = /\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)/g;

export function hasAnsi(text: string): boolean {
  return text.includes("\x1b");
}

export function stripAnsi(text: string): string {
  return hasAnsi(text) ? text.replace(ESCAPE, "") : text;
}

// Named colors follow the theme so red stays readable on both backgrounds.
const NAMED_FG: Record<string, string> = {
  black: "text-surface-900 dark:text-surface-300",
  red: "text-red-600 dark:text-red-400",
  green: "text-green-700 dark:text-green-400",
  yellow: "text-amber-600 dark:text-yellow-300",
  blue: "text-blue-600 dark:text-blue-400",
  magenta: "text-fuchsia-600 dark:text-fuchsia-400",
  cyan: "text-cyan-700 dark:text-cyan-300",
  white: "text-surface-500 dark:text-surface-100",
};
const NAMED_BG: Record<string, string> = {
  black: "bg-surface-900 text-surface-0",
  red: "bg-red-500/25",
  green: "bg-green-500/25",
  yellow: "bg-yellow-400/30",
  blue: "bg-blue-500/25",
  magenta: "bg-fuchsia-500/25",
  cyan: "bg-cyan-500/25",
  white: "bg-surface-200 dark:bg-surface-700",
};

function palette(n: number): string {
  if (n >= 232) {
    const v = 8 + (n - 232) * 10;
    return `rgb(${v}, ${v}, ${v})`;
  }
  const i = n - 16;
  const level = (c: number) => (c === 0 ? 0 : 55 + c * 40);
  return `rgb(${level(Math.floor(i / 36))}, ${level(Math.floor(i / 6) % 6)}, ${level(i % 6)})`;
}

interface Color {
  cls?: string;
  css?: string;
}

function color(
  name: string | null | undefined,
  truecolor: string | null | undefined,
  named: Record<string, string>,
): Color {
  if (!name) return {};
  if (name === "ansi-truecolor") {
    return truecolor ? { css: `rgb(${truecolor})` } : {};
  }
  const pal = /^ansi-palette-(\d+)$/.exec(name);
  if (pal) {
    const n = Number(pal[1]);
    return n >= 16 ? { css: palette(n) } : {};
  }
  const base = name.replace(/^ansi-(bright-)?/, "");
  return named[base] ? { cls: named[base] } : {};
}

export function ansiSegments(text: string): AnsiSegment[] {
  if (!hasAnsi(text)) return [{ text }];
  const out: AnsiSegment[] = [];
  for (const entry of Anser.ansiToJson(text, {
    json: true,
    remove_empty: true,
    use_classes: true,
  })) {
    if (!entry.content) continue;
    const decorations = new Set(entry.decorations ?? []);
    const reverse = decorations.has("reverse");
    const fg = color(
      reverse ? entry.bg : entry.fg,
      reverse ? entry.bg_truecolor : entry.fg_truecolor,
      NAMED_FG,
    );
    const bg = color(
      reverse ? entry.fg : entry.bg,
      reverse ? entry.fg_truecolor : entry.bg_truecolor,
      NAMED_BG,
    );
    const segment: AnsiSegment = { text: stripAnsi(entry.content) };
    if (fg.cls) segment.fgClass = fg.cls;
    if (fg.css) segment.fg = fg.css;
    if (bg.cls) segment.bgClass = bg.cls;
    if (bg.css) segment.bg = bg.css;
    if (decorations.has("bold")) segment.bold = true;
    if (decorations.has("dim")) segment.dim = true;
    if (decorations.has("italic")) segment.italic = true;
    if (decorations.has("underline")) segment.underline = true;
    out.push(segment);
  }
  return out.length ? out : [{ text: stripAnsi(text) }];
}
