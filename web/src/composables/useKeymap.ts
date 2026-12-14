import { useEventListener } from "@vueuse/core";
import { activeTabHost, cycleTab, focusNextPane, nthTab } from "./useTabHost";
import { KeyCommand, matchKey } from "./keymap";
import { PanelCommand, runPanelCommand } from "./panelCommands";

export interface KeymapHandlers {
  palette: () => void;
  shortcuts: () => void;
  toggleSidebar: () => void;
  toggleTree?: () => void;
  modalOpen?: () => boolean;
}

function anotherModalOpen(): boolean {
  return Boolean(
    document.querySelector(
      '[role="dialog"][aria-modal="true"], [role="alertdialog"]',
    ),
  );
}

// The app-wide shortcuts. Tab shortcuts act on whichever tab strip is in view
// and stand down while a dialog is open.
export function useKeymap(handlers: KeymapHandlers): void {
  useEventListener(window, "keydown", (e: KeyboardEvent) => {
    const match = matchKey(e);
    if (!match) return;
    const modal = handlers.modalOpen?.() ?? anotherModalOpen();
    if (match.command === KeyCommand.Palette) {
      e.preventDefault();
      handlers.palette();
      return;
    }
    if (modal) return;
    const host = activeTabHost();
    switch (match.command) {
      case KeyCommand.Shortcuts:
        e.preventDefault();
        handlers.shortcuts();
        return;
      case KeyCommand.ToggleSidebar:
        e.preventDefault();
        handlers.toggleSidebar();
        return;
      case KeyCommand.ToggleTree:
        if (!handlers.toggleTree) return;
        e.preventDefault();
        handlers.toggleTree();
        return;
      case KeyCommand.CloseTab: {
        const id = host?.active();
        if (!host || !id) return;
        e.preventDefault();
        host.close(id);
        return;
      }
      case KeyCommand.NextTab:
      case KeyCommand.PrevTab:
        if (!host) return;
        e.preventDefault();
        cycleTab(host, match.command === KeyCommand.NextTab ? 1 : -1);
        return;
      case KeyCommand.Location:
        // Only from a tab; elsewhere the key keeps its browser meaning.
        if (runPanelCommand(PanelCommand.Location, e.target))
          e.preventDefault();
        return;
      case KeyCommand.MoveTab: {
        const id = host?.active();
        if (!host?.move || !id) return;
        e.preventDefault();
        host.move(id);
        return;
      }
      case KeyCommand.NextPane:
        if (focusNextPane()) e.preventDefault();
        return;
      case KeyCommand.NthTab:
        if (!host) return;
        e.preventDefault();
        nthTab(host, match.arg ?? 1);
        return;
    }
  });
}
