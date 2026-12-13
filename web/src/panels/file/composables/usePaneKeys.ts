import { isMac } from "@/composables/keymap";

export interface PaneKeyHandlers {
  editPath: () => void;
  toggleDual: () => void;
  back: () => unknown;
  forward: () => unknown;
  up: () => unknown;
  properties: () => unknown;
  // Moves focus to the other pane; false when there is no other pane.
  switchPane: () => boolean;
}

const TEXT_ENTRY =
  "input, textarea, select, [contenteditable=''], [contenteditable='true'], .cm-editor, .monaco-editor";

function inTextEntry(target: EventTarget | null): boolean {
  return Boolean((target as HTMLElement | null)?.closest?.(TEXT_ENTRY));
}

// File-manager keys that work anywhere in the pane: ⌘L on a Mac, Ctrl+L
// elsewhere, edits the path,
// F7 toggles the second pane, F6 and Ctrl+Tab switch between the two panes,
// Alt+←/→/↑ walk the history and Alt+Enter shows properties. Alt chords stand
// down in text fields, where they edit text. With one pane, F6 and Ctrl+Tab
// keep their browser and workbench meaning.
export function usePaneKeys(handlers: PaneKeyHandlers, mac = isMac) {
  return function onKeydown(event: KeyboardEvent): void {
    const mod = event.ctrlKey || event.metaKey;
    const platformMod = mac
      ? event.metaKey && !event.ctrlKey
      : event.ctrlKey && !event.metaKey;
    if (platformMod && !event.altKey && event.key.toLowerCase() === "l") {
      event.preventDefault();
      handlers.editPath();
      return;
    }
    if (event.key === "F7" && !mod && !event.altKey && !event.shiftKey) {
      event.preventDefault();
      handlers.toggleDual();
      return;
    }
    const paneSwitch =
      (event.key === "F6" && !mod && !event.altKey && !event.shiftKey) ||
      (event.key === "Tab" && event.ctrlKey && !event.metaKey && !event.altKey);
    if (paneSwitch) {
      if (handlers.switchPane()) event.preventDefault();
      return;
    }
    if (!event.altKey || mod || inTextEntry(event.target)) return;
    const run = {
      ArrowLeft: handlers.back,
      ArrowRight: handlers.forward,
      ArrowUp: handlers.up,
      Enter: handlers.properties,
    }[event.key];
    if (!run) return;
    event.preventDefault();
    void run();
  };
}
