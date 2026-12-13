import { afterEach, describe, expect, it } from "vitest";
import { nextTick } from "vue";
import { getCM } from "@replit/codemirror-vim";
import { createCodeMirrorEditor } from "./codemirror";
import { usePreferencesState } from "./stores/preferences";

async function settle(): Promise<void> {
  for (let i = 0; i < 5; i++) {
    await nextTick();
    await new Promise((r) => setTimeout(r, 0));
  }
}

afterEach(() => {
  usePreferencesState().reset();
  document.body.innerHTML = "";
});

describe("editor keymap preference", () => {
  it("leaves editors on the default keymap", async () => {
    const parent = document.body.appendChild(document.createElement("div"));
    const editor = createCodeMirrorEditor(parent, { value: "x" });
    await settle();
    expect(getCM(editor.view)).toBeNull();
    editor.view.destroy();
  });

  it("loads vim for new editors and switches open editors live", async () => {
    usePreferencesState().update({ editorKeymap: "vim" });
    const parent = document.body.appendChild(document.createElement("div"));
    const editor = createCodeMirrorEditor(parent, { value: "x" });
    await settle();
    expect(getCM(editor.view)).not.toBeNull();

    usePreferencesState().update({ editorKeymap: "default" });
    await settle();
    expect(getCM(editor.view)).toBeNull();
    editor.view.destroy();
  });
});
