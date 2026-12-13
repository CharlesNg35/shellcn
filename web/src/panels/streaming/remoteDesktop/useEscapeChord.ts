import { useEventListener } from "@vueuse/core";
import type { Ref } from "vue";

export const ESCAPE_CHORD_LABEL = "Ctrl+Alt+Shift";

const MODIFIER_KEYS = new Set(["Control", "Alt", "Shift"]);

// A focused remote desktop forwards every key, Tab and Escape included, so it
// would trap keyboard users. Pressing Ctrl+Alt+Shift together hands focus back
// to the page. The listener runs in the capture phase, before the desktop's
// own key handler sees the final modifier.
export function useEscapeChord(
  el: Ref<HTMLElement | null>,
  onEscape: () => void,
): void {
  useEventListener(
    el,
    "keydown",
    (event: KeyboardEvent) => {
      if (!MODIFIER_KEYS.has(event.key)) return;
      if (!(event.ctrlKey && event.altKey && event.shiftKey)) return;
      event.preventDefault();
      event.stopPropagation();
      onEscape();
    },
    { capture: true },
  );
}
