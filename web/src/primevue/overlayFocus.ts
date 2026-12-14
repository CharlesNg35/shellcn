// PrimeVue's Dialog hands focus back to the control that opened it when it
// closes; its Drawer does not, so focus fell to <body>. These transition hooks
// do the same for every drawer, unless the user has already moved focus on.
const openers = new WeakMap<Element, HTMLElement>();

export function rememberDrawerOpener(drawer: Element): void {
  const active = document.activeElement;
  if (active instanceof HTMLElement && active !== document.body) {
    openers.set(drawer, active);
  }
}

export function returnDrawerFocus(drawer: Element): void {
  const opener = openers.get(drawer);
  openers.delete(drawer);
  const active = document.activeElement;
  const lost = !active || active === document.body || drawer.contains(active);
  if (opener?.isConnected && lost) opener.focus({ preventScroll: true });
}

// FocusTrap's sentinels are focusable spans that bounce focus to the first
// control, so they would defeat the choice below.
const NOT_SENTINEL = ':not([data-p-hidden-focusable="true"])';
export const FOCUSABLE = [
  "button:not([disabled])",
  "a[href]",
  "input:not([disabled]):not([type=hidden])",
  "select:not([disabled])",
  "textarea:not([disabled])",
  `[tabindex]:not([tabindex="-1"])${NOT_SENTINEL}`,
].join(",");

// A popover opened by a click is a small dialog, but PrimeVue only moves focus
// into it for an [autofocus] child. Without one, Tab from the trigger walked
// the whole page before reaching the popover, which sits at the end of <body>.
// A date picker or select opens its own panel on focus, so when one comes
// first the popover's content takes focus and Tab reaches the field next.
export function focusIntoPopover(popover: Element): void {
  if (popover.contains(document.activeElement)) return;
  const first = [...popover.querySelectorAll<HTMLElement>(FOCUSABLE)].find(
    (el) =>
      typeof el.checkVisibility === "function" ? el.checkVisibility() : true,
  );
  if (!first) return;
  if (first.getAttribute("role") !== "combobox") {
    first.focus({ preventScroll: true });
    return;
  }
  // The content element, not the root, is where Popover listens for Escape.
  const host =
    popover.querySelector<HTMLElement>('[data-pc-section="content"]') ??
    popover;
  if (!(host instanceof HTMLElement)) return;
  if (!host.hasAttribute("tabindex")) host.tabIndex = -1;
  host.focus({ preventScroll: true });
}
