export interface JsonToken {
  text: string;
  class?: string;
}

const TOKEN =
  /("(?:[^"\\]|\\.)*")(\s*:)?|\b(true|false|null)\b|(-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)/g;

const KEY = "text-sky-700 dark:text-sky-300";
const STRING = "text-emerald-700 dark:text-emerald-300";
const NUMBER = "text-amber-700 dark:text-amber-300";
const LITERAL = "text-fuchsia-700 dark:text-fuchsia-300";

// Splits pretty-printed JSON into coloured keys, strings, numbers and
// literals; punctuation and whitespace stay plain.
export function jsonTokens(pretty: string): JsonToken[] {
  const out: JsonToken[] = [];
  let at = 0;
  for (const m of pretty.matchAll(TOKEN)) {
    const start = m.index ?? 0;
    if (start > at) out.push({ text: pretty.slice(at, start) });
    if (m[1] !== undefined) {
      out.push({ text: m[1], class: m[2] ? KEY : STRING });
      if (m[2]) out.push({ text: m[2] });
    } else if (m[3] !== undefined) {
      out.push({ text: m[3], class: LITERAL });
    } else {
      out.push({ text: m[4], class: NUMBER });
    }
    at = start + m[0].length;
  }
  if (at < pretty.length) out.push({ text: pretty.slice(at) });
  return out;
}
