import {
  isMacPlatform,
  terminalShortcutHelp,
} from "@/panels/streaming/terminal/keymap";

export const isMac = isMacPlatform();

export const KeyCommand = {
  Palette: "palette",
  Shortcuts: "shortcuts",
  CloseTab: "closeTab",
  NextTab: "nextTab",
  PrevTab: "prevTab",
  NthTab: "nthTab",
  ToggleSidebar: "toggleSidebar",
  Location: "location",
  ToggleTree: "toggleTree",
  MoveTab: "moveTab",
  NextPane: "nextPane",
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

// Browsers keep ⌘W, ⌘1–9 and ⌘⌥←/→ for their own tabs, and on macOS ⌥ chords
// type characters (⌥5 is "[" on many layouts). So on a Mac the workbench tab
// keys use Ctrl, which never types text and which the browser leaves alone;
// Ctrl+1–9 is also VS Code's "open editor at index" there. Elsewhere Alt is
// free of browser bindings, and is skipped inside text fields where AltGr
// chords type characters.
export function shortcutKeys(mac = isMac) {
  const mod = mac ? "⌘" : "Ctrl";
  const tab = mac ? "Ctrl" : "Alt";
  return {
    palette: `${mod} K`,
    paletteAnywhere: `${mod} Shift P`,
    sidebar: `${mod} B`,
    location: `${mod} L`,
    tree: `${tab} \\`,
    closeTab: `${tab} W`,
    nextTab: mac ? [`${tab} ]`] : [`${tab} ]`, "Ctrl Tab"],
    prevTab: mac ? [`${tab} [`] : [`${tab} [`, "Ctrl Shift Tab"],
    nthTab: `${tab} 1…8`,
    lastTab: `${tab} 9`,
    moveTab: `${tab} .`,
    nextPane: `${tab} ,`,
  };
}

export function shortcutHelp(mac = isMac): ShortcutHelp[] {
  const k = shortcutKeys(mac);
  return [
    {
      keys: [k.palette],
      label: "Open the command palette",
      section: "General",
    },
    {
      keys: [k.paletteAnywhere],
      label: "Open the palette, even from a terminal or editor",
      section: "General",
    },
    { keys: ["?"], label: "Show keyboard shortcuts", section: "General" },
    { keys: [k.sidebar], label: "Toggle the sidebar", section: "General" },
    {
      keys: [k.tree],
      label: "Show or hide the resource tree",
      section: "General",
    },
    { keys: [k.closeTab], label: "Close the current tab", section: "Tabs" },
    { keys: k.nextTab, label: "Next tab", section: "Tabs" },
    { keys: k.prevTab, label: "Previous tab", section: "Tabs" },
    { keys: [k.nthTab], label: "Go to tab 1–8", section: "Tabs" },
    {
      keys: [k.location],
      label: "Edit the path of the panel the focused tab shows",
      section: "Tabs",
    },
    { keys: [k.lastTab], label: "Go to the last tab", section: "Tabs" },
    {
      keys: [k.moveTab],
      label: "Move the tab to the other pane",
      section: "Tabs",
    },
    {
      keys: [k.nextPane],
      label: "Focus the other pane",
      section: "Tabs",
    },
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
    ...tableShortcutHelp(mac),
    ...terminalShortcutHelp(mac),
  ];
}

function tableShortcutHelp(mac: boolean): ShortcutHelp[] {
  const mod = mac ? "⌘" : "Ctrl";
  const section = "Tables";
  return [
    {
      keys: ["↑ ↓ ← →", "Home", "End"],
      label: "Move between cells, or between column headers",
      section,
    },
    { keys: ["Shift ↑ ↓ ← →"], label: "Extend the cell range", section },
    { keys: [`${mod} C`], label: "Copy the cell or range", section },
    {
      keys: ["Enter", "F2"],
      label: "Edit or open a cell; reach a column header's controls",
      section,
    },
    { keys: ["Esc"], label: "Leave a header's controls", section },
    {
      keys: ["Space"],
      label: "Select the row; sort from a column header",
      section,
    },
    {
      keys: ["Shift F10"],
      label: "Open the row menu, or a column header's menu",
      section,
    },
    { keys: ["Alt ↓"], label: "Open a column header's menu", section },
  ];
}

export const SHORTCUTS = shortcutHelp();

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

function tabKey(e: KeyboardEvent, mac: boolean): KeyMatch | null {
  if (e.shiftKey || e.metaKey) return null;
  if (mac ? !e.ctrlKey || e.altKey : !e.altKey || e.ctrlKey) return null;
  if (!mac && (isTextEntry(e.target) || e.getModifierState?.("AltGraph"))) {
    return null;
  }
  if (e.code === "KeyW") return { command: KeyCommand.CloseTab };
  if (e.code === "Backslash") return { command: KeyCommand.ToggleTree };
  if (e.code === "Period") return { command: KeyCommand.MoveTab };
  if (e.code === "Comma") return { command: KeyCommand.NextPane };
  if (e.code === "BracketRight") return { command: KeyCommand.NextTab };
  if (e.code === "BracketLeft") return { command: KeyCommand.PrevTab };
  const digit = /^Digit([1-9])$/.exec(e.code);
  if (digit) return { command: KeyCommand.NthTab, arg: Number(digit[1]) };
  return null;
}

export function matchKey(e: KeyboardEvent, mac = isMac): KeyMatch | null {
  if (e.isComposing || e.defaultPrevented) return null;
  const key = e.key.toLowerCase();
  const mod = mac ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey;
  // The one way out of a focused terminal or editor; shells leave it unbound.
  if (mod && e.shiftKey && !e.altKey && key === "p") {
    return { command: KeyCommand.Palette };
  }
  if (capturesKeys(e.target)) return null;

  if (mod && !e.altKey && !e.shiftKey) {
    if (key === "k") return { command: KeyCommand.Palette };
    if (key === "b") return { command: KeyCommand.ToggleSidebar };
    if (key === "l") return { command: KeyCommand.Location };
  }
  if (!mac && e.ctrlKey && !e.altKey && !e.metaKey && e.key === "Tab") {
    return { command: e.shiftKey ? KeyCommand.PrevTab : KeyCommand.NextTab };
  }
  const tab = tabKey(e, mac);
  if (tab) return tab;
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
