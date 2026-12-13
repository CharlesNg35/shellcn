import type { Plugin } from "vue";

const SURFACES = '[data-pc-name="dialog"],[data-pc-name="drawer"]';
const APP_ROOT = "#app";
const ESCAPE_LAYERS = `${SURFACES},[data-pc-name="popover"]`;

function shown(el: HTMLElement): boolean {
  if (typeof el.checkVisibility === "function") return el.checkVisibility();
  return !el.hidden && el.style.display !== "none";
}

// A popup floats when it sits outside the dialog (appended to the body) or
// is positioned over it; a results list laid out inside the dialog, like the
// command palette's, is part of the dialog and Escape still closes it.
function floats(popup: HTMLElement, surface: Element | null): boolean {
  if (!surface?.contains(popup)) return true;
  for (let el: HTMLElement | null = popup; el && el !== surface;) {
    const position = getComputedStyle(el).position;
    if (position === "absolute" || position === "fixed") return true;
    el = el.parentElement;
  }
  return false;
}

// A button that opens a dialog (a notification bell, say) does not own
// Escape: the dialog it controls closes on its own.
const LIST_POPUPS = new Set(["true", "listbox", "menu", "tree", "grid"]);

// An expanded combobox (whatever its popup, a date picker's is a dialog), or
// an editor with an open completion list (aria-haspopup), owns Escape only
// while the popup it controls is shown. A combobox is judged by aria-expanded
// alone: a closed select keeps aria-haspopup, and its list lingers in the DOM
// while it fades out.
function ownsOpenPopup(target: Element): boolean {
  const expanded =
    target.getAttribute("role") === "combobox"
      ? target.getAttribute("aria-expanded") === "true"
      : LIST_POPUPS.has(target.getAttribute("aria-haspopup") ?? "");
  const id = target.getAttribute("aria-controls");
  if (!expanded || !id) return false;
  const popup = document.getElementById(id);
  return Boolean(
    popup && shown(popup) && floats(popup, target.closest(SURFACES)),
  );
}

// Escape belongs to the innermost layer: an open listbox, menu, date panel,
// popover or completion list inside a dialog. Those handle Escape on their
// own element, but PrimeVue's Dialog and Drawer also close on any Escape
// reaching the document, so one keypress would close both layers.
export function escapeOwnedByOverlay(target: EventTarget | null): boolean {
  if (!(target instanceof Element)) return false;
  if (ownsOpenPopup(target)) return true;
  if (target === document.body || target === document.documentElement) {
    return false;
  }
  if (target.closest(SURFACES) || target.closest(APP_ROOT)) return false;
  return [...document.querySelectorAll<HTMLElement>(SURFACES)].some(shown);
}

// PrimeVue's Select and MultiSelect stop Escape even while closed, so a dialog
// or popover never hears it when one of them has focus. A closed combobox has
// nothing of its own to close, so its Escape belongs to the layer around it.
function closedComboboxInSurface(target: EventTarget | null): boolean {
  return (
    target instanceof Element &&
    target.getAttribute("role") === "combobox" &&
    target.getAttribute("aria-expanded") !== "true" &&
    target.closest(ESCAPE_LAYERS) !== null
  );
}

const claimed = new WeakSet<Event>();

// A component that uses Escape for itself while its popup is closed (an
// autocomplete cancelling a pending search, say) claims it, so the closed
// combobox's Escape is not handed on to the dialog around it.
export function claimEscape(event: Event): void {
  claimed.add(event);
  event.stopPropagation();
}

export function installOverlayEscape(doc: Document = document): () => void {
  let consumed = false;
  let swallowed: KeyboardEvent | null = null;
  const view = doc.defaultView ?? window;

  // Decided before the overlay's own handler runs, which hides it.
  const capture = (event: KeyboardEvent): void => {
    if (event.key !== "Escape" || event.isComposing) {
      consumed = false;
      return;
    }
    consumed = escapeOwnedByOverlay(event.target);
    if (consumed || !closedComboboxInSurface(event.target)) return;
    swallowed = event;
    view.setTimeout(() => {
      if (swallowed !== event) return;
      swallowed = null;
      if (claimed.has(event)) return;
      doc.dispatchEvent(
        new KeyboardEvent("keydown", { key: "Escape", code: "Escape" }),
      );
    });
  };
  const bubble = (event: KeyboardEvent): void => {
    if (event.key !== "Escape" || !consumed) return;
    consumed = false;
    event.stopPropagation();
  };
  const reached = (event: KeyboardEvent): void => {
    if (event === swallowed) swallowed = null;
  };

  view.addEventListener("keydown", capture, true);
  doc.body.addEventListener("keydown", bubble);
  doc.addEventListener("keydown", reached);
  return () => {
    view.removeEventListener("keydown", capture, true);
    doc.body.removeEventListener("keydown", bubble);
    doc.removeEventListener("keydown", reached);
  };
}

export const OverlayEscape: Plugin = {
  install() {
    if (typeof document !== "undefined") installOverlayEscape();
  },
};
