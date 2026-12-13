import { nextTick, onMounted, onUnmounted, ref, watch, type Ref } from "vue";
import type { KeyBinding } from "@codemirror/view";
import type {
  CodeMirrorCompletion,
  CodeMirrorEditor,
  EditorMark,
} from "@/codemirror";
import { useAliveGuard } from "@/composables/panelLifecycle";
import { useTheme } from "@/composables/useTheme";

interface Options {
  query: Ref<string>;
  language: Ref<string>;
  ariaLabel: Ref<string>;
  keys: KeyBinding[];
  loadCompletions: () => Promise<CodeMirrorCompletion[]>;
}

export type Selection = { from: number; to: number };

// useQueryCodeEditor hosts the lazily loaded CodeMirror editor of a query
// panel, with a plain textarea when it cannot load. Until it has loaded every
// call is a no-op and the query ref is the source of truth.
export function useQueryCodeEditor(opts: Options) {
  const container = ref<HTMLElement | null>(null);
  const loading = ref(true);
  const fallback = ref(false);
  const hasSelection = ref(false);
  const { alive } = useAliveGuard();
  const { isDark } = useTheme();
  let editor: CodeMirrorEditor | null = null;
  let cm: typeof import("@/codemirror") | null = null;
  let completions: CodeMirrorCompletion[] = [];
  let completionRequest = 0;

  function sync(): void {
    if (editor && cm) opts.query.value = cm.editorValue(editor);
  }

  function selection(): Selection | null {
    return editor && cm ? cm.editorSelection(editor) : null;
  }

  function setMarks(marks: EditorMark[]): void {
    cm?.setEditorMarks(editor, marks);
  }

  function setValue(text: string): void {
    opts.query.value = text;
    cm?.setEditorValue(editor, text);
  }

  function setLanguage(language: string): void {
    cm?.setEditorLanguage(editor, language);
  }

  function focusAt(pos: number): void {
    cm?.focusEditorAt(editor, pos);
  }

  function focus(): void {
    editor?.view.focus();
  }

  function remeasure(): void {
    editor?.view.requestMeasure();
  }

  // replace swaps a range (the whole text when none is given) and selects the
  // inserted text, as one undoable change.
  function replace(text: string, range?: Selection): void {
    if (!editor) {
      opts.query.value = text;
      return;
    }
    const from = range?.from ?? 0;
    const to = range?.to ?? editor.view.state.doc.length;
    editor.view.dispatch({
      changes: { from, to, insert: text },
      selection: { anchor: from, head: from + text.length },
    });
    sync();
  }

  async function refreshCompletions(): Promise<void> {
    const request = ++completionRequest;
    const items = await opts.loadCompletions();
    if (request !== completionRequest || !alive()) return;
    completions = items;
    cm?.setEditorCompletions(editor, items, opts.language.value);
  }

  onMounted(async () => {
    await nextTick();
    if (!alive()) return;
    if (!container.value) {
      fallback.value = true;
      loading.value = false;
      return;
    }
    try {
      const helpers = await import("@/codemirror");
      if (!alive() || !container.value) return;
      cm = helpers;
      editor = helpers.createCodeMirrorEditor(container.value, {
        value: opts.query.value,
        language: opts.language.value,
        ariaLabel: opts.ariaLabel.value,
        completions,
        keys: opts.keys,
        onChange(value) {
          opts.query.value = value;
        },
        onSelectionChange() {
          const sel = helpers.editorSelection(editor);
          hasSelection.value = sel.to > sel.from;
        },
      });
      editor.view.requestMeasure();
    } catch {
      if (alive()) fallback.value = true;
    } finally {
      if (alive()) loading.value = false;
    }
    if (alive() && !fallback.value) void refreshCompletions();
  });

  watch(isDark, () => cm?.syncCodeMirrorTheme(editor));

  onUnmounted(() => {
    completionRequest += 1;
    try {
      editor?.view.destroy();
    } catch {
      /* already disposed */
    }
    editor = null;
  });

  return {
    container,
    loading,
    fallback,
    hasSelection,
    sync,
    selection,
    setMarks,
    setValue,
    setLanguage,
    focusAt,
    focus,
    remeasure,
    replace,
    refreshCompletions,
  };
}

export type QueryCodeEditor = ReturnType<typeof useQueryCodeEditor>;
