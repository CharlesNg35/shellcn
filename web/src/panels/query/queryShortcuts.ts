const mac =
  typeof navigator !== "undefined" &&
  /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);

// CodeMirror key names: Mod is Cmd on macOS and Ctrl elsewhere.
export const QUERY_KEYS = {
  run: "Mod-Enter",
  runAll: "Shift-Mod-Enter",
  explain: "Mod-e",
  format: "Shift-Alt-f",
  history: "Mod-h",
} as const;

export type QueryShortcut = keyof typeof QUERY_KEYS;

const MAC_SYMBOLS: Record<string, string> = {
  Mod: "⌘",
  Shift: "⇧",
  Alt: "⌥",
  Enter: "↵",
};

// shortcutLabel renders a binding for people: "Ctrl+Shift+Enter" or "⇧⌘↵".
export function shortcutLabel(name: QueryShortcut): string {
  const parts = QUERY_KEYS[name].split("-");
  if (mac) {
    const order = ["Shift", "Alt", "Mod"];
    const mods = order.filter((m) => parts.includes(m));
    const key = parts.filter((p) => !order.includes(p)).join("");
    return [...mods, key]
      .map((p) => MAC_SYMBOLS[p] ?? p.toUpperCase())
      .join("");
  }
  return parts
    .map((p) => (p === "Mod" ? "Ctrl" : p.length === 1 ? p.toUpperCase() : p))
    .join("+");
}

// ariaShortcut is the aria-keyshortcuts value of a binding.
export function ariaShortcut(name: QueryShortcut): string {
  return QUERY_KEYS[name]
    .split("-")
    .map((p) => (p === "Mod" ? (mac ? "Meta" : "Control") : p))
    .join("+");
}
