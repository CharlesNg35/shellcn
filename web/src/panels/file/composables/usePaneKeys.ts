export interface PaneKeyHandlers {
  editPath: () => void;
  toggleDual: () => void;
  back: () => unknown;
  forward: () => unknown;
  up: () => unknown;
  properties: () => unknown;
}

const TEXT_ENTRY =
  "input, textarea, select, [contenteditable=''], [contenteditable='true'], .cm-editor, .monaco-editor";

function inTextEntry(target: EventTarget | null): boolean {
  return Boolean((target as HTMLElement | null)?.closest?.(TEXT_ENTRY));
}

// File-manager keys that work anywhere in the pane: Ctrl/⌘+L edits the path,
// F7 toggles the second pane, Alt+←/→/↑ walk the history and Alt+Enter shows
// properties. Alt chords stand down in text fields, where they edit text.
export function usePaneKeys(handlers: PaneKeyHandlers) {
  return function onKeydown(event: KeyboardEvent): void {
    const mod = event.ctrlKey || event.metaKey;
    if (mod && !event.altKey && event.key.toLowerCase() === "l") {
      event.preventDefault();
      handlers.editPath();
      return;
    }
    if (event.key === "F7" && !mod && !event.altKey && !event.shiftKey) {
      event.preventDefault();
      handlers.toggleDual();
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
