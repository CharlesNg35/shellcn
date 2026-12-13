import { watch } from "vue";
import type { Compartment, Extension } from "@codemirror/state";
import { ViewPlugin, type EditorView } from "@codemirror/view";
import { usePreferencesState, type EditorKeymap } from "./stores/preferences";

interface KeymapHost {
  view: EditorView;
  compartment: Compartment;
}

const hosts = new Set<KeymapHost>();
let watching = false;

// The vim and emacs engines are large, so they load only for users who chose
// them.
export async function editorKeymapExtension(
  mode: EditorKeymap,
): Promise<Extension> {
  switch (mode) {
    case "vim":
      return (await import("@replit/codemirror-vim")).vim({ status: true });
    case "emacs":
      return (await import("@replit/codemirror-emacs")).emacs();
    default:
      return [];
  }
}

async function reconfigure(
  host: KeymapHost,
  mode: EditorKeymap,
): Promise<void> {
  const extension = await editorKeymapExtension(mode);
  try {
    host.view.dispatch({ effects: host.compartment.reconfigure(extension) });
  } catch {
    hosts.delete(host);
  }
}

function startWatching(): void {
  if (watching) return;
  watching = true;
  const prefs = usePreferencesState();
  watch(
    () => prefs.values.value.editorKeymap,
    (mode) => {
      for (const host of [...hosts]) {
        if (!host.view.dom.isConnected) hosts.delete(host);
        else void reconfigure(host, mode);
      }
    },
  );
}

// Applies the preferred keymap to an editor whose extensions place
// `compartment` before every other keymap, and keeps it in sync with later
// preference changes until the editor is destroyed. Registration lives in a
// view plugin so destroy() always releases the editor.
export function editorKeymapSync(compartment: Compartment): Extension {
  return ViewPlugin.define((view) => {
    startWatching();
    const host = { view, compartment };
    hosts.add(host);
    const mode = usePreferencesState().values.value.editorKeymap;
    if (mode !== "default") queueMicrotask(() => void reconfigure(host, mode));
    return {
      destroy() {
        hosts.delete(host);
      },
    };
  });
}

export function trackedEditorCount(): number {
  return hosts.size;
}
