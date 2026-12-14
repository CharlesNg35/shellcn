import type { Extension, Text } from "@codemirror/state";
import { EditorView, ViewPlugin } from "@codemirror/view";

// Past this size a keystroke no longer copies the whole document out: the
// copy is made once typing pauses, on blur, or when the text is read.
export const LARGE_DOC_CHARS = 200_000;
export const LARGE_DOC_DELAY_MS = 250;

const texts = new WeakMap<Text, string>();

// A Text is immutable, so its string is made once and the same string is
// handed back after: comparing it with what a caller stored is a pointer check.
export function docText(doc: Text): string {
  let text = texts.get(doc);
  if (text === undefined) {
    text = doc.toString();
    texts.set(doc, text);
  }
  return text;
}

export interface ChangeReporter {
  extension: Extension;
  flush(): void;
}

export function changeReporter(
  onChange: (value: string) => void,
): ChangeReporter {
  let view: EditorView | null = null;
  let timer: ReturnType<typeof setTimeout> | undefined;

  function cancel(): void {
    clearTimeout(timer);
    timer = undefined;
  }

  function flush(): void {
    if (timer === undefined || !view) return;
    cancel();
    onChange(docText(view.state.doc));
  }

  const extension: Extension = [
    EditorView.updateListener.of((update) => {
      if (!update.docChanged) return;
      view = update.view;
      cancel();
      if (update.state.doc.length <= LARGE_DOC_CHARS) {
        onChange(docText(update.state.doc));
        return;
      }
      timer = setTimeout(flush, LARGE_DOC_DELAY_MS);
    }),
    EditorView.domEventHandlers({ blur: () => flush() }),
    // A pending report would land after the caller has moved on (a reload
    // replaces the editor), so it is dropped; the caller reads the text first.
    ViewPlugin.define(() => ({ destroy: cancel })),
  ];
  return { extension, flush };
}
