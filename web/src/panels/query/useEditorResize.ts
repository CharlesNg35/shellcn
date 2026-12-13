import { onUnmounted, ref } from "vue";
import { useStorage } from "@vueuse/core";

export const MIN_EDITOR_HEIGHT = 72;
export const MAX_EDITOR_HEIGHT = 640;
export const DEFAULT_EDITOR_HEIGHT = 160;

// useEditorResize owns the drag handle between the editor and its results:
// pointer drag, arrow keys and double-click reset, remembered per browser.
export function useEditorResize(storageKey: string) {
  const height = useStorage(storageKey, DEFAULT_EDITOR_HEIGHT);
  const resizing = ref(false);

  function set(value: number): void {
    const next = Number.isFinite(value)
      ? Math.round(value)
      : DEFAULT_EDITOR_HEIGHT;
    height.value = Math.min(
      MAX_EDITOR_HEIGHT,
      Math.max(MIN_EDITOR_HEIGHT, next),
    );
  }
  set(height.value);

  let startY = 0;
  let startHeight = 0;
  let capture: { el: HTMLElement; pointerId: number } | null = null;
  let cursorBefore = "";
  let userSelectBefore = "";

  function onMove(event: PointerEvent): void {
    set(startHeight + event.clientY - startY);
  }

  function stop(): void {
    if (capture?.el.hasPointerCapture?.(capture.pointerId)) {
      capture.el.releasePointerCapture(capture.pointerId);
    }
    capture = null;
    if (resizing.value) {
      document.documentElement.style.cursor = cursorBefore;
      document.body.style.userSelect = userSelectBefore;
    }
    resizing.value = false;
    window.removeEventListener("pointermove", onMove);
    window.removeEventListener("pointerup", stop);
    window.removeEventListener("pointercancel", stop);
  }

  function start(event: PointerEvent): void {
    const el = event.currentTarget;
    if (el instanceof HTMLElement && el.setPointerCapture) {
      el.setPointerCapture(event.pointerId);
      capture = { el, pointerId: event.pointerId };
    }
    startY = event.clientY;
    startHeight = height.value;
    cursorBefore = document.documentElement.style.cursor;
    userSelectBefore = document.body.style.userSelect;
    document.documentElement.style.cursor = "row-resize";
    document.body.style.userSelect = "none";
    resizing.value = true;
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", stop);
    window.addEventListener("pointercancel", stop);
  }

  function onKeydown(event: KeyboardEvent): void {
    const steps: Record<string, number> = { ArrowUp: -16, ArrowDown: 16 };
    if (event.key in steps) {
      event.preventDefault();
      set(height.value + steps[event.key]);
    } else if (event.key === "Home") {
      event.preventDefault();
      set(DEFAULT_EDITOR_HEIGHT);
    }
  }

  function reset(): void {
    set(DEFAULT_EDITOR_HEIGHT);
  }

  onUnmounted(stop);

  return { height, resizing, start, onKeydown, reset };
}

export type EditorResize = ReturnType<typeof useEditorResize>;
