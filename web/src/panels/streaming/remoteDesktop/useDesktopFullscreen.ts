import { watch, type Ref } from "vue";
import { useFullscreen } from "@vueuse/core";

interface KeyboardLock {
  lock(keys?: string[]): Promise<void>;
  unlock(): void;
}

function keyboardLock(): KeyboardLock | undefined {
  return (navigator as Navigator & { keyboard?: KeyboardLock }).keyboard;
}

// Full screen for the desktop panel. Where the Keyboard Lock API exists
// (Chromium), it also captures Esc, the Windows key and Alt+Tab, so they reach
// the remote machine; holding Esc still leaves full screen.
export function useDesktopFullscreen(el: Ref<HTMLElement | null>) {
  const { isFullscreen, toggle, exit } = useFullscreen(el);

  watch(isFullscreen, (on) => {
    const kb = keyboardLock();
    if (!kb) return;
    if (on) void kb.lock().catch(() => undefined);
    else kb.unlock();
  });

  return { isFullscreen, toggle, exit };
}
