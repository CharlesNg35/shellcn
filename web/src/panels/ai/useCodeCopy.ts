import { useNotify } from "@/composables/useNotify";
import { CODE_COPY_CLASS } from "./markdownRenderer";

const COPIED_MS = 1500;

export function useCodeCopy() {
  const notify = useNotify();

  async function onClick(event: MouseEvent): Promise<void> {
    const target = event.target;
    if (!(target instanceof Element)) return;
    const button = target.closest<HTMLButtonElement>(`.${CODE_COPY_CLASS}`);
    const code = button?.parentElement?.querySelector("pre code, pre");
    if (!button || !code) return;
    try {
      await navigator.clipboard.writeText(code.textContent ?? "");
      button.textContent = "Copied";
      setTimeout(() => (button.textContent = "Copy"), COPIED_MS);
      notify.success("Code copied");
    } catch {
      notify.error("Copy failed", "The clipboard is not available.");
    }
  }

  return { onClick };
}
