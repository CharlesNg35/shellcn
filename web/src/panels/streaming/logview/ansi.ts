import Anser from "anser";

export interface AnsiSegment {
  text: string;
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

function rgb(value: string | null | undefined): string | undefined {
  return value ? `rgb(${value})` : undefined;
}

export function ansiSegments(text: string): AnsiSegment[] {
  if (!hasAnsi(text)) return [{ text }];
  const out: AnsiSegment[] = [];
  for (const entry of Anser.ansiToJson(text, {
    json: true,
    remove_empty: true,
  })) {
    if (!entry.content) continue;
    const decorations = new Set(entry.decorations ?? []);
    const reverse = decorations.has("reverse");
    const fg = rgb(reverse ? entry.bg : entry.fg);
    const bg = rgb(reverse ? entry.fg : entry.bg);
    const segment: AnsiSegment = { text: stripAnsi(entry.content) };
    if (fg) segment.fg = fg;
    if (bg) segment.bg = bg;
    if (decorations.has("bold")) segment.bold = true;
    if (decorations.has("dim")) segment.dim = true;
    if (decorations.has("italic")) segment.italic = true;
    if (decorations.has("underline")) segment.underline = true;
    out.push(segment);
  }
  return out.length ? out : [{ text: stripAnsi(text) }];
}
