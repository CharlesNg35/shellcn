import { FOCUSABLE } from "./overlayFocus";

function visible(el: HTMLElement): boolean {
  return typeof el.checkVisibility === "function" ? el.checkVisibility() : true;
}

// The panel's first control, if nothing readable comes before it.
function leadingControl(panel: HTMLElement): HTMLElement | null {
  const first = [...panel.querySelectorAll<HTMLElement>(FOCUSABLE)].find(
    visible,
  );
  if (!first) return null;
  const walker = document.createTreeWalker(panel, NodeFilter.SHOW_TEXT);
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    if (!node.textContent?.trim()) continue;
    if (first.contains(node)) return first;
    const parent = node.parentElement;
    if (parent && !visible(parent)) continue;
    const before =
      first.compareDocumentPosition(node) & Node.DOCUMENT_POSITION_FOLLOWING;
    return before ? first : null;
  }
  return first;
}

// A tab panel is a tab stop so text-only content can be reached and scrolled.
// When it opens on a control, the stop only delays that control, so a
// keyboard user tabbing in lands on the control, and tabbing back out of it
// returns to the tab.
export function onTabPanelFocus(event: FocusEvent): void {
  const panel = event.currentTarget;
  if (!(panel instanceof HTMLElement) || event.target !== panel) return;
  if (!panel.matches(":focus-visible")) return;
  const control = leadingControl(panel);
  if (!control) return;
  const from = event.relatedTarget;
  if (from instanceof Node && panel.contains(from)) {
    const tab = [
      ...document.querySelectorAll<HTMLElement>('[role="tab"]'),
    ].find((t) => panel.id && t.getAttribute("aria-controls") === panel.id);
    tab?.focus();
    return;
  }
  control.focus();
}
