const NON_TEXT_INPUTS = new Set([
  "button",
  "checkbox",
  "radio",
  "file",
  "submit",
  "reset",
]);

const FOCUSABLE =
  'input:not([type="hidden"]):not([disabled]), textarea:not([disabled]), select:not([disabled]), button:not([disabled]), [tabindex]:not([tabindex="-1"]), [contenteditable="true"]';

// isImplicitSubmit reports Enter in a single-line text input, or Ctrl/Cmd+Enter
// anywhere (including multi-line editors). Comboboxes keep Enter for choosing
// an option.
export function isImplicitSubmit(event: KeyboardEvent): boolean {
  if (event.key !== "Enter" || event.isComposing || event.defaultPrevented) {
    return false;
  }
  if (event.ctrlKey || event.metaKey) return true;
  if (event.shiftKey || event.altKey) return false;
  const target = event.target;
  if (!(target instanceof HTMLInputElement)) return false;
  if (NON_TEXT_INPUTS.has(target.type)) return false;
  return target.getAttribute("role") !== "combobox";
}

// focusFirstInvalid moves focus to the first control marked invalid, falling
// back to the first focusable element inside an invalid field wrapper.
export function focusFirstInvalid(root: HTMLElement | null): void {
  if (!root) return;
  const marked = root.querySelector<HTMLElement>(
    '[aria-invalid="true"], [data-invalid="true"]',
  );
  if (!marked) return;
  const target = marked.matches(FOCUSABLE)
    ? marked
    : marked.querySelector<HTMLElement>(FOCUSABLE);
  (target ?? marked).scrollIntoView?.({ block: "center" });
  target?.focus({ preventScroll: true });
}
