export const isMac =
  typeof navigator !== "undefined" &&
  /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);

export const KeyCommand = {
  Palette: "palette",
  Shortcuts: "shortcuts",
  CloseTab: "closeTab",
  NextTab: "nextTab",
  PrevTab: "prevTab",
  NthTab: "nthTab",
  ToggleSidebar: "toggleSidebar",
} as const;
export type KeyCommand = (typeof KeyCommand)[keyof typeof KeyCommand];

export interface KeyMatch {
  command: KeyCommand;
  arg?: number;
}

export interface ShortcutHelp {
  keys: string[];
  label: string;
  section: string;
}

const mod = isMac ? "⌘" : "Ctrl";
const alt = isMac ? "⌥" : "Alt";

export const SHORTCUTS: ShortcutHelp[] = [
  { keys: [`${mod} K`], label: "Open the command palette", section: "General" },
  {
    keys: [`${mod} Shift P`],
    label: "Open the palette, even from a terminal or editor",
    section: "General",
  },
  { keys: ["?"], label: "Show keyboard shortcuts", section: "General" },
  { keys: [`${mod} B`], label: "Toggle the sidebar", section: "General" },
  { keys: [`${alt} W`], label: "Close the current tab", section: "Tabs" },
  {
    keys: [`${alt} ]`, `Ctrl Tab`],
    label: "Next tab",
    section: "Tabs",
  },
  {
    keys: [`${alt} [`, `Ctrl Shift Tab`],
    label: "Previous tab",
    section: "Tabs",
  },
  { keys: [`${alt} 1…8`], label: "Go to tab 1–8", section: "Tabs" },
  { keys: [`${alt} 9`], label: "Go to the last tab", section: "Tabs" },
  {
    keys: ["↑", "↓", "Enter"],
    label: "Move and run in the palette",
    section: "Command palette",
  },
  {
    keys: ["Esc"],
    label: "Close the palette or a dialog",
    section: "Command palette",
  },
];

const CAPTURE_SELECTOR =
  ".xterm, .cm-editor, .monaco-editor, canvas, [data-keymap-capture]";

// Terminals, code editors and remote desktops own every key while focused:
// the shell needs Ctrl+K, Ctrl+W and Alt+digits for itself.
export function capturesKeys(target: EventTarget | null): boolean {
  return target instanceof Element && Boolean(target.closest(CAPTURE_SELECTOR));
}

export function isTextEntry(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  if (target.isContentEditable) return true;
  const tag = target.tagName;
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT";
}

function modKey(e: KeyboardEvent): boolean {
  return isMac ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey;
}

export function matchKey(e: KeyboardEvent): KeyMatch | null {
  if (e.isComposing || e.defaultPrevented) return null;
  const key = e.key.toLowerCase();
  // The one way out of a focused terminal or editor; shells leave it unbound.
  if (modKey(e) && e.shiftKey && !e.altKey && key === "p") {
    return { command: KeyCommand.Palette };
  }
  if (capturesKeys(e.target)) return null;

  if (modKey(e) && !e.altKey) {
    if (key === "k" && !e.shiftKey) return { command: KeyCommand.Palette };
    if (key === "p" && e.shiftKey) return { command: KeyCommand.Palette };
    if (key === "b" && !e.shiftKey)
      return { command: KeyCommand.ToggleSidebar };
  }
  if (e.ctrlKey && !e.altKey && !e.metaKey && e.key === "Tab") {
    return { command: e.shiftKey ? KeyCommand.PrevTab : KeyCommand.NextTab };
  }
  if (e.altKey && !e.ctrlKey && !e.metaKey) {
    if (e.code === "KeyW") return { command: KeyCommand.CloseTab };
    if (e.code === "BracketRight") return { command: KeyCommand.NextTab };
    if (e.code === "BracketLeft") return { command: KeyCommand.PrevTab };
    const digit = /^Digit([1-9])$/.exec(e.code);
    if (digit) return { command: KeyCommand.NthTab, arg: Number(digit[1]) };
  }
  if (
    e.key === "?" &&
    !e.ctrlKey &&
    !e.metaKey &&
    !e.altKey &&
    !isTextEntry(e.target)
  ) {
    return { command: KeyCommand.Shortcuts };
  }
  return null;
}
