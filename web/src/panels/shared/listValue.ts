// listItems reads a list column's value as its item texts: an array of
// scalars, or one string as a single item. Anything else is not a list.
export function listItems(value: unknown): string[] | null {
  if (typeof value === "string") return value === "" ? [] : [value];
  if (!Array.isArray(value)) return null;
  const items: string[] = [];
  for (const item of value) {
    if (item === null || item === undefined || item === "") continue;
    if (typeof item === "object") return null;
    items.push(String(item));
  }
  return items;
}

export function listText(items: readonly string[]): string {
  return items.join(", ");
}
