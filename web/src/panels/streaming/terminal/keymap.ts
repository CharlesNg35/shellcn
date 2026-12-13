export const TerminalCommand = {
  Find: "find",
  Copy: "copy",
  Paste: "paste",
  Clear: "clear",
  ZoomIn: "zoomIn",
  ZoomOut: "zoomOut",
  ZoomReset: "zoomReset",
  // Tab belongs to the shell, so keyboard users need another way out.
  FocusToolbar: "focusToolbar",
  SplitRight: "splitRight",
  SplitDown: "splitDown",
  ClosePane: "closePane",
  NextPane: "nextPane",
  PreviousPane: "previousPane",
  Broadcast: "broadcast",
  SaveOutput: "saveOutput",
} as const;
export type TerminalCommand =
  (typeof TerminalCommand)[keyof typeof TerminalCommand];

// Only a terminal inside a split grid claims these; elsewhere the keys reach
// the shell untouched.
export const PANE_COMMANDS: ReadonlySet<TerminalCommand> = new Set([
  TerminalCommand.SplitRight,
  TerminalCommand.SplitDown,
  TerminalCommand.ClosePane,
  TerminalCommand.NextPane,
  TerminalCommand.PreviousPane,
  TerminalCommand.Broadcast,
]);

type KeyLike = Pick<
  KeyboardEvent,
  "type" | "code" | "ctrlKey" | "shiftKey" | "altKey" | "metaKey"
> & { key?: string };

const byLetter: Record<string, TerminalCommand> = {
  f: TerminalCommand.Find,
  c: TerminalCommand.Copy,
  v: TerminalCommand.Paste,
  k: TerminalCommand.Clear,
  l: TerminalCommand.FocusToolbar,
  d: TerminalCommand.SplitRight,
  e: TerminalCommand.SplitDown,
  x: TerminalCommand.ClosePane,
  b: TerminalCommand.Broadcast,
  s: TerminalCommand.SaveOutput,
};

// Physical keys: the fallback for layouts without Latin letters, and the only
// match for zoom, whose printed character changes with Shift.
const byCode: Record<string, TerminalCommand> = {
  KeyF: TerminalCommand.Find,
  KeyC: TerminalCommand.Copy,
  KeyV: TerminalCommand.Paste,
  KeyK: TerminalCommand.Clear,
  KeyL: TerminalCommand.FocusToolbar,
  KeyD: TerminalCommand.SplitRight,
  KeyE: TerminalCommand.SplitDown,
  KeyX: TerminalCommand.ClosePane,
  KeyB: TerminalCommand.Broadcast,
  KeyS: TerminalCommand.SaveOutput,
  BracketRight: TerminalCommand.NextPane,
  BracketLeft: TerminalCommand.PreviousPane,
  Equal: TerminalCommand.ZoomIn,
  NumpadAdd: TerminalCommand.ZoomIn,
  Minus: TerminalCommand.ZoomOut,
  NumpadSubtract: TerminalCommand.ZoomOut,
  Digit0: TerminalCommand.ZoomReset,
  Numpad0: TerminalCommand.ZoomReset,
};

// Copy and paste already work natively with ⌘ on macOS (xterm handles the
// clipboard events), so only the app-level commands are bound there.
const nativeOnMac = new Set<TerminalCommand>([
  TerminalCommand.Copy,
  TerminalCommand.Paste,
]);

// ⌘L focuses the browser's address bar and ⌘X cuts, so on macOS these take ⇧.
const shiftOnMac = new Set<TerminalCommand>([
  TerminalCommand.FocusToolbar,
  TerminalCommand.ClosePane,
]);

export function isMacPlatform(
  nav:
    | Pick<Navigator, "platform" | "userAgent">
    | undefined = globalThis.navigator,
): boolean {
  if (!nav) return false;
  return /mac|iphone|ipad/i.test(nav.platform || nav.userAgent || "");
}

// Terminal shortcuts never use a bare Ctrl chord: Ctrl+F, Ctrl+K, Ctrl+- and
// friends belong to the shell, readline and full-screen apps. Like Windows
// Terminal and GNOME Terminal, the app claims Ctrl+Shift chords instead, and ⌘
// chords on macOS where the terminal never receives them.
export function terminalShortcut(
  e: KeyLike,
  mac: boolean,
): TerminalCommand | null {
  if (e.type !== "keydown" || e.altKey) return null;
  const command = commandFor(e);
  if (!command) return null;
  if (mac) {
    if (!e.metaKey || e.ctrlKey || nativeOnMac.has(command)) return null;
    if (shiftOnMac.has(command) !== e.shiftKey) return null;
    return command;
  }
  if (!e.ctrlKey || !e.shiftKey || e.metaKey) return null;
  return command;
}

// Letters follow the layout (Ctrl+Shift+C is the key that prints C on Dvorak
// too, matching the label shown); non-Latin layouts fall back to the position.
function commandFor(e: KeyLike): TerminalCommand | null {
  const letter = e.key?.length === 1 ? e.key.toLowerCase() : "";
  if (/^[a-z]$/.test(letter)) return byLetter[letter] ?? null;
  return byCode[e.code] ?? null;
}

const labels: Record<TerminalCommand, string> = {
  find: "F",
  copy: "C",
  paste: "V",
  clear: "K",
  zoomIn: "=",
  zoomOut: "-",
  zoomReset: "0",
  focusToolbar: "L",
  splitRight: "D",
  splitDown: "E",
  closePane: "X",
  nextPane: "]",
  previousPane: "[",
  broadcast: "B",
  saveOutput: "S",
};

export function shortcutLabel(command: TerminalCommand, mac: boolean): string {
  if (!mac) return `Ctrl+Shift+${labels[command]}`;
  return `${shiftOnMac.has(command) ? "⇧" : ""}⌘${labels[command]}`;
}
