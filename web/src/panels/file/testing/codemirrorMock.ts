export interface MockEditor {
  value: string;
  readOnly: boolean;
  setValue(value: string): void;
  emitChange(): void;
}

export const mockEditors: MockEditor[] = [];

export function codemirrorMockModule() {
  return {
    createCodeMirrorEditor: (
      _container: HTMLElement,
      options: {
        value: string;
        readOnly?: boolean;
        onChange?: (value: string) => void;
      },
    ) => {
      let value = options.value;
      const editor = {
        get value() {
          return value;
        },
        readOnly: Boolean(options.readOnly),
        setValue(next: string) {
          value = next;
        },
        emitChange() {
          options.onChange?.(value);
        },
        view: { destroy() {} },
      };
      mockEditors.push(editor);
      return editor;
    },
    editorValue: (editor: { value: string } | null) => editor?.value ?? "",
    setEditorValue: (
      editor: { setValue(value: string): void } | null,
      value: string,
    ) => editor?.setValue(value),
    setEditorLanguage: () => {},
    setEditorReadOnly: (editor: MockEditor | null, readOnly: boolean) => {
      if (editor) editor.readOnly = readOnly;
    },
    syncCodeMirrorTheme: () => {},
  };
}
