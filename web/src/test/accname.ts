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
