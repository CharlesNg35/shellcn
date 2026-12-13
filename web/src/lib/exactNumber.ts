const NUMERIC = /^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$/;

export function isNumericText(text: string): boolean {
  return NUMERIC.test(text.trim());
}

// exactNumber turns numeric text into a JS number only when the number holds
// it digit for digit; a bigint or a long decimal stays the text it was typed as.
export function exactNumber(text: string): number | string {
  const t = text.trim();
  const n = Number(t);
  if (Number.isSafeInteger(n) && String(n) === t.replace(/^\+/, "")) return n;
  if (Number.isFinite(n) && !Number.isInteger(n) && String(n) === t) return n;
  return t;
}

export function numericError(value: unknown): string | null {
  if (value === null || value === undefined || value === "") return null;
  if (typeof value === "number")
    return Number.isFinite(value) ? null : "Must be a number.";
  return typeof value === "string" && isNumericText(value)
    ? null
    : "Must be a number.";
}
