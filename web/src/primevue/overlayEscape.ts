import type { Plugin } from "vue";

const SURFACES = '[data-pc-name="dialog"],[data-pc-name="drawer"]';
const APP_ROOT = "#app";

// Escape belongs to the innermost layer: an open listbox, menu, date panel or
// popover inside a dialog. Those handle Escape on their own element, but
// PrimeVue's Dialog and Drawer also close on any Escape reaching the document,
// so one keypress would close both layers.
export function escapeOwnedByOverlay(target: EventTarget | null): boolean {
  if (!(target instanceof Element)) return false;
  if (
    target.getAttribute("role") === "combobox" &&
    target.getAttribute("aria-expanded") === "true"
  ) {
    return true;
  }
  if (target === document.body || target === document.documentElement) {
    return false;
  }
  if (target.closest(SURFACES) || target.closest(APP_ROOT)) return false;
  return document.querySelector(SURFACES) !== null;
}

export function installOverlayEscape(doc: Document = document): () => void {
  let consumed = false;
  const view = doc.defaultView ?? window;

  // Decided before the overlay's own handler runs, which hides it.
  const capture = (event: KeyboardEvent): void => {
    consumed =
      event.key === "Escape" &&
      !event.isComposing &&
      escapeOwnedByOverlay(event.target);
  };
  const bubble = (event: KeyboardEvent): void => {
    if (event.key !== "Escape" || !consumed) return;
    consumed = false;
    event.stopPropagation();
  };

  view.addEventListener("keydown", capture, true);
  doc.body.addEventListener("keydown", bubble);
  return () => {
    view.removeEventListener("keydown", capture, true);
    doc.body.removeEventListener("keydown", bubble);
  };
}

export const OverlayEscape: Plugin = {
  install() {
    if (typeof document !== "undefined") installOverlayEscape();
  },
};
