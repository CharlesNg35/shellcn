import { computed, type ShallowRef } from "vue";
import { useToast } from "primevue/usetoast";
import type { Terminal } from "@xterm/xterm";
import { writeClipboardText } from "./clipboardWrite";

// Reading has no fallback outside a secure context, so callers check canRead
// and leave paste to the browser's own shortcut and menu.
export function useTerminalClipboard(
  term: ShallowRef<Terminal | null>,
  pasteHint: () => string,
  insert: (text: string) => void = (text) => term.value?.paste(text),
) {
  const toast = useToast();
  const canRead = computed(
    () =>
      globalThis.isSecureContext === true &&
      typeof navigator.clipboard?.readText === "function",
  );

  async function copy(text = term.value?.getSelection() ?? ""): Promise<void> {
    if (!text) {
      toast.add({
        severity: "info",
        summary: "Nothing selected",
        detail: "Select terminal text to copy it.",
        life: 2500,
      });
      return;
    }
    if (await writeClipboardText(text)) {
      toast.add({ severity: "success", summary: "Copied", life: 1500 });
      return;
    }
    toast.add({
      severity: "error",
      summary: "Copy failed",
      detail: "The browser blocked clipboard access.",
      life: 4000,
    });
  }

  async function copySilently(text: string): Promise<void> {
    if (text) await writeClipboardText(text);
  }

  async function paste(): Promise<void> {
    const t = term.value;
    if (!t) return;
    try {
      const text = await navigator.clipboard.readText();
      if (text) insert(text);
      t.focus();
    } catch {
      toast.add({
        severity: "warn",
        summary: "Paste blocked",
        detail: `The browser did not allow clipboard access. Use ${pasteHint()} instead.`,
        life: 5000,
      });
    }
  }

  return { copy, copySilently, paste, canRead };
}
