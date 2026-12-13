import type { KeyStroke, QualityPreset } from "./types";

const k = (keysym: number, code: string | null): KeyStroke => ({
  keysym,
  code,
});

const CTRL = k(0xffe3, "ControlLeft");
const ALT = k(0xffe9, "AltLeft");
const SHIFT = k(0xffe1, "ShiftLeft");
const SUPER = k(0xffeb, "MetaLeft");

export interface KeyCombo {
  id: string;
  label: string;
  keys: KeyStroke[];
}

// Keys the local OS or browser would otherwise swallow, sent as a press of
// every key in order followed by releases in reverse.
export const KEY_COMBOS: KeyCombo[] = [
  { id: "cad", label: "Ctrl+Alt+Del", keys: [CTRL, ALT, k(0xffff, "Delete")] },
  { id: "win", label: "Windows key", keys: [SUPER] },
  { id: "alt-tab", label: "Alt+Tab", keys: [ALT, k(0xff09, "Tab")] },
  { id: "alt-f4", label: "Alt+F4", keys: [ALT, k(0xffc1, "F4")] },
  { id: "ctrl-esc", label: "Ctrl+Esc", keys: [CTRL, k(0xff1b, "Escape")] },
  {
    id: "ctrl-shift-esc",
    label: "Ctrl+Shift+Esc",
    keys: [CTRL, SHIFT, k(0xff1b, "Escape")],
  },
  { id: "win-l", label: "Win+L (lock)", keys: [SUPER, k(0x6c, "KeyL")] },
  { id: "print", label: "Print Screen", keys: [k(0xff61, "PrintScreen")] },
  { id: "escape", label: "Escape", keys: [k(0xff1b, "Escape")] },
  {
    id: "ctrl-alt-backspace",
    label: "Ctrl+Alt+Backspace",
    keys: [CTRL, ALT, k(0xff08, "Backspace")],
  },
  ...[1, 2, 7].map((n) => ({
    id: `ctrl-alt-f${n}`,
    label: `Ctrl+Alt+F${n}`,
    keys: [CTRL, ALT, k(0xffbd + n, `F${n}`)],
  })),
];

// keysymFor maps a typed character to the keysym that produces it: Latin-1
// characters are their own keysym, other code points use the Unicode range.
export function keysymFor(char: string): number | null {
  const cp = char.codePointAt(0);
  if (cp === undefined) return null;
  if (char === "\n") return 0xff0d;
  if (char === "\t") return 0xff09;
  if (cp < 0x20 || (cp >= 0x7f && cp < 0xa0)) return null;
  if (cp < 0x100) return cp;
  return 0x01000000 + cp;
}

export const QUALITY_LEVELS: Record<
  QualityPreset,
  { quality: number; compression: number }
> = {
  high: { quality: 9, compression: 1 },
  balanced: { quality: 6, compression: 2 },
  low: { quality: 2, compression: 9 },
};
