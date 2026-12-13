import { computed, ref, shallowRef, watch, type Ref } from "vue";
import { hexDump } from "../kvValue";
import type { KVDetail, KVEntry } from "./types";

function stringify(value: unknown): string {
  return typeof value === "string"
    ? value
    : JSON.stringify(value ?? "", null, 2);
}

export interface KVValueOptions {
  writable: Ref<boolean>;
  selected: Ref<KVEntry | null>;
}

// The loaded value and its editor: what may be edited, and whether it was.
export function useKVValue(options: KVValueOptions) {
  // A value can be large, so it is held shallowly and compared against the text
  // it loaded as rather than re-serialized on every keystroke.
  const detail = shallowRef<KVDetail | null>(null);
  const original = ref("");
  const editor = ref("");
  const type = ref("string");
  const valueError = ref<string | null>(null);

  const binary = computed(() => detail.value?.valueEncoding === "base64");
  const readOnlyReason = computed(() => {
    if (detail.value?.readOnly) return detail.value.readOnly;
    if (binary.value)
      return "This value is binary data, shown as a hex dump and read-only here.";
    return "";
  });
  const editable = computed(
    () => options.writable.value && !!detail.value && !readOnlyReason.value,
  );
  const editorLanguage = computed(() =>
    !binary.value &&
    (type.value !== "string" || /^\s*[[{]/.test(original.value))
      ? "json"
      : "plaintext",
  );
  const dirty = computed(() => {
    if (!editable.value || !detail.value) {
      return false;
    }
    const currentType =
      detail.value.type ?? options.selected.value?.type ?? "string";
    return editor.value !== original.value || type.value !== currentType;
  });

  function show(loaded: KVDetail | null): void {
    detail.value = loaded;
    valueError.value = null;
    original.value = !loaded
      ? ""
      : loaded.valueEncoding === "base64"
        ? hexDump(String(loaded.value ?? ""))
        : stringify(loaded.value);
    editor.value = original.value;
  }

  // Metadata such as the expiry can change without touching the value.
  function patch(meta: Pick<KVDetail, "ttl">): void {
    if (detail.value) detail.value = { ...detail.value, ...meta };
  }

  watch(editor, () => (valueError.value = null));

  return {
    detail,
    editor,
    type,
    valueError,
    readOnlyReason,
    editable,
    editorLanguage,
    dirty,
    show,
    patch,
  };
}
