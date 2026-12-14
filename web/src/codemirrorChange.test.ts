import { afterEach, describe, expect, it, vi } from "vitest";
import {
  createCodeMirrorEditor,
  editorValue,
  setEditorValue,
  type CodeMirrorEditor,
} from "./codemirror";
import {
  LARGE_DOC_CHARS,
  LARGE_DOC_DELAY_MS,
  docText,
} from "./codemirrorChange";

let editor: CodeMirrorEditor | null = null;

function mount(value: string, onChange = vi.fn(), onDocChanged = vi.fn()) {
  editor = createCodeMirrorEditor(document.createElement("div"), {
    value,
    onChange,
    onDocChanged,
  });
  return { onChange, onDocChanged, view: editor.view };
}

function type(text: string): void {
  const view = editor!.view;
  view.dispatch({ changes: { from: view.state.doc.length, insert: text } });
}

afterEach(() => {
  editor?.view.destroy();
  editor = null;
  vi.useRealTimers();
});

describe("editor change reports", () => {
  it("report a small document on every change", () => {
    const { onChange } = mount("a");
    type("b");
    expect(onChange).toHaveBeenLastCalledWith("ab");
  });

  it("hold a large document's text back until typing pauses", () => {
    vi.useFakeTimers();
    const big = "x".repeat(LARGE_DOC_CHARS + 1);
    const { onChange, onDocChanged } = mount(big);
    type("1");
    type("2");
    expect(onDocChanged).toHaveBeenCalledTimes(2);
    expect(onChange).not.toHaveBeenCalled();
    vi.advanceTimersByTime(LARGE_DOC_DELAY_MS);
    expect(onChange).toHaveBeenCalledOnce();
    expect(onChange).toHaveBeenLastCalledWith(`${big}12`);
  });

  it("deliver a held-back change when the text is read", () => {
    vi.useFakeTimers();
    const { onChange } = mount("x".repeat(LARGE_DOC_CHARS + 1));
    type("!");
    expect(editorValue(editor).endsWith("!")).toBe(true);
    expect(onChange).toHaveBeenCalledOnce();
    vi.advanceTimersByTime(LARGE_DOC_DELAY_MS);
    expect(onChange).toHaveBeenCalledOnce();
  });

  it("drop a held-back change when the editor is destroyed", () => {
    vi.useFakeTimers();
    const { onChange, view } = mount("x".repeat(LARGE_DOC_CHARS + 1));
    type("!");
    view.destroy();
    editor = null;
    vi.advanceTimersByTime(LARGE_DOC_DELAY_MS);
    expect(onChange).not.toHaveBeenCalled();
  });

  it("copy a document out once, so echoing it back costs no compare", () => {
    const { onChange, view } = mount("a");
    type("b");
    const reported = onChange.mock.calls[0][0] as string;
    expect(docText(view.state.doc)).toBe(reported);
    const spy = vi.spyOn(view.state.doc, "toString");
    setEditorValue(editor, reported);
    expect(spy).not.toHaveBeenCalled();
    expect(view.state.doc.toString()).toBe("ab");
  });
});
