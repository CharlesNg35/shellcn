import { computed, ref, watch, type Ref } from "vue";
import { useLocalStorage, useTimeoutFn } from "@vueuse/core";

// Height of the strip at the top of the screen that reveals the toolbar.
export const REVEAL_EDGE_PX = 8;
const HIDE_AFTER_MS = 1200;

// In full screen the toolbar floats over the desktop and slides away, like the
// connection bar of a native RDP client: pointing at the top edge or focusing
// it brings it back, and pinning keeps it shown. Outside full screen it stays
// docked above the desktop.
export function useToolbarReveal(fullscreen: Ref<boolean>) {
  const pinned = useLocalStorage("shellcn.desktop.toolbar-pinned", false);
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
    onPointerMove,
    onToolbarEnter,
    onToolbarLeave,
  };
}
