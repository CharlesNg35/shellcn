import type { Ref, ShallowRef } from "vue";
import { useEventListener } from "@vueuse/core";
import type { Terminal } from "@xterm/xterm";

// Copies a selection when the mouse that made it is released, like iTerm and
// Windows Terminal. Selections made any other way (a Find hit, Select all)
// change xterm's selection too but must not overwrite the clipboard.
export function useCopyOnSelect(
  host: Ref<HTMLElement | null>,
  term: ShallowRef<Terminal | null>,
  enabled: Ref<boolean>,
  copy: (text: string) => void,
) {
  let selecting = false;

  useEventListener(
    host,
    "mousedown",
    (event: MouseEvent) => {
      selecting = event.button === 0;
    },
    { capture: true },
  );
  // The drag can end outside the terminal.
  useEventListener(globalThis, "mouseup", () => {
    if (!selecting) return;
    selecting = false;
    const t = term.value;
    if (!enabled.value || !t?.hasSelection()) return;
    copy(t.getSelection());
  });
}
