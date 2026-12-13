const NUMERIC = /^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$/;

export function isNumericText(text: string): boolean {
  return NUMERIC.test(text.trim());
}

// plainDecimal writes numeric text without an exponent ("1e3" → "1000",
// "-1.5e-2" → "-0.015") by moving the decimal point, so no digit is lost and
// an integer column never receives exponent notation.
export function plainDecimal(text: string): string {
  const m = /^([+-]?)(\d*)(?:\.(\d*))?[eE]([+-]?\d+)$/.exec(text.trim());
  if (!m) return text.trim();
  const [, sign, int = "", frac = "", exp] = m;
  const digits = int + frac;
  const point = int.length + Number(exp);
  let out: string;
  if (point <= 0) out = `0.${"0".repeat(-point)}${digits}`;
  else if (point >= digits.length)
    out = digits + "0".repeat(point - digits.length);
  else out = `${digits.slice(0, point)}.${digits.slice(point)}`;
  out = out.replace(/^0+(?=\d)/, "");
  if (out.includes(".")) out = out.replace(/\.?0+$/, "");
  if (out === "" || /^0*\.?0*$/.test(out)) return "0";
  return (sign === "-" ? "-" : "") + out;
}

// exactNumber turns numeric text into a JS number only when the number holds
// it digit for digit; a bigint or a long decimal stays the text it was typed
// as, always without an exponent.
export function exactNumber(text: string): number | string {
  const t = isNumericText(text) ? plainDecimal(text) : text.trim();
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
