import { computed, ref, watch, type Ref } from "vue";
import { useLocalStorage, useTimeoutFn } from "@vueuse/core";

// Height of the strip at the top of the screen that reveals the toolbar.
export const REVEAL_EDGE_PX = 8;
const HIDE_AFTER_MS = 1200;

// In full screen a panel's toolbar floats over its content and slides away,
// like the connection bar of a native RDP client: pointing at the top edge or
// focusing it brings it back, and pinning (stored under pinKey) keeps it shown.
// Outside full screen it stays docked.
export function useToolbarReveal(fullscreen: Ref<boolean>, pinKey: string) {
  const pinned = useLocalStorage(pinKey, false);
  const hovered = ref(false);
  const focused = ref(false);
  const engaged = ref(false);
  const peek = ref(false);
  const floating = computed(() => fullscreen.value && !pinned.value);

  const hide = useTimeoutFn(() => (peek.value = false), HIDE_AFTER_MS, {
    immediate: false,
  });

  const shown = computed(
    () =>
      !floating.value ||
      peek.value ||
      hovered.value ||
      focused.value ||
      engaged.value,
  );

  // Entering full screen shows the bar briefly so the user knows where it is.
  watch(floating, (on) => {
    if (!on) return;
    peek.value = true;
    hide.start();
  });

  function onPointerMove(event: PointerEvent, top: number): void {
    if (!floating.value || event.clientY - top > REVEAL_EDGE_PX) return;
    peek.value = true;
    hide.stop();
  }

  // Keyboard focus keeps the bar shown; the focus a click leaves on a
  // button does not, or the bar would never hide after Full screen.
  function onFocusIn(event: FocusEvent): void {
    const target = event.target as Element | null;
    focused.value = !!target?.matches(":focus-visible");
  }

  function onFocusOut(): void {
    focused.value = false;
  }

  function onToolbarEnter(): void {
    hovered.value = true;
    hide.stop();
  }

  function onToolbarLeave(): void {
    hovered.value = false;
    hide.start();
  }

  return {
    pinned,
    floating,
    shown,
    focused,
    engaged,
    onFocusIn,
    onFocusOut,
    onPointerMove,
    onToolbarEnter,
    onToolbarLeave,
  };
}
