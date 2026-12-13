const TOGGLE =
  ':scope > [data-pc-section="nodecontent"] > [data-pc-section="nodetogglebutton"]';
const FIRST_CHILD = ':scope > [role="group"] > [role="treeitem"]';

function moveFocus(from: HTMLElement, to: HTMLElement): void {
  from.tabIndex = -1;
  to.tabIndex = 0;
  to.focus();
}

// PrimeVue's Tree moves focus on Right as it expands, so a lazy node whose
// children have not arrived yet sends focus to its next sibling, and Right on
// an open node does nothing. The tree pattern wants Right to open a closed
// node in place and to step into an open one.
export function onTreeKeydownCapture(event: KeyboardEvent): void {
  if (event.key !== "ArrowRight" || event.altKey || event.ctrlKey) return;
  const item = event.target;
  if (
    !(item instanceof HTMLElement) ||
    item.getAttribute("role") !== "treeitem"
  )
    return;
  const toggle = item.querySelector<HTMLElement>(TOGGLE);
  if (!toggle || toggle.getAttribute("data-p-leaf") === "true") return;

  event.preventDefault();
  event.stopPropagation();
  if (item.getAttribute("aria-expanded") === "true") {
    const child = item.querySelector<HTMLElement>(FIRST_CHILD);
    if (child) moveFocus(item, child);
    return;
  }
  toggle.click();
}
