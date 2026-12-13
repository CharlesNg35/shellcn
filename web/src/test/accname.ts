// The name aria-labelledby gives an element; a reference to the element
// itself contributes its own aria-label.
export function labelledByName(el: Element): string {
  return (el.getAttribute("aria-labelledby") ?? "")
    .split(/\s+/)
    .filter(Boolean)
    .map((id) =>
      id === el.id
        ? el.getAttribute("aria-label")
        : document.getElementById(id)?.textContent,
    )
    .join(" ")
    .replace(/\s+/g, " ")
    .trim();
}

// Comboboxes under root whose name is missing or is only their shown value,
// which is what PrimeVue's Select falls back to when its label can't reach it.
export function comboboxesNamedByValue(root: ParentNode = document): string[] {
  return [...root.querySelectorAll<HTMLElement>('[role="combobox"]')]
    .filter((el) => {
      const labels =
        el instanceof HTMLInputElement
          ? [...(el.labels ?? [])].map((l) => l.textContent).join(" ")
          : "";
      const name =
        labelledByName(el) || el.getAttribute("aria-label") || labels;
      const value = (el.textContent ?? "").replace(/\s+/g, " ").trim();
      return name.trim() === "" || name.trim() === value;
    })
    .map((el) => el.id || el.outerHTML.slice(0, 80));
}
