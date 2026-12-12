export const TerminalCommand = {
  Find: "find",
  Copy: "copy",
  Paste: "paste",
  Clear: "clear",
  ZoomIn: "zoomIn",
  ZoomOut: "zoomOut",
  ZoomReset: "zoomReset",
} as const;
export type TerminalCommand =
  (typeof TerminalCommand)[keyof typeof TerminalCommand];

type KeyLike = Pick<
  KeyboardEvent,
  "type" | "code" | "ctrlKey" | "shiftKey" | "altKey" | "metaKey"
>;

const byCode: Record<string, TerminalCommand> = {
  KeyF: TerminalCommand.Find,
  KeyC: TerminalCommand.Copy,
  KeyV: TerminalCommand.Paste,
  KeyK: TerminalCommand.Clear,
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
  const command = byCode[e.code];
  if (!command) return null;
  if (mac) {
    if (!e.metaKey || e.ctrlKey || nativeOnMac.has(command)) return null;
    return command;
  }
  if (!e.ctrlKey || !e.shiftKey || e.metaKey) return null;
  return command;
}

const labels: Record<TerminalCommand, string> = {
  find: "F",
  copy: "C",
  paste: "V",
  clear: "K",
  zoomIn: "=",
  zoomOut: "-",
  zoomReset: "0",
};

export function shortcutLabel(command: TerminalCommand, mac: boolean): string {
  return mac ? `⌘${labels[command]}` : `Ctrl+Shift+${labels[command]}`;
}
