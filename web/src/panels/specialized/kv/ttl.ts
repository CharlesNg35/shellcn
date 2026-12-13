const STEPS: Array<[number, string]> = [
  [86400, "d"],
  [3600, "h"],
  [60, "m"],
  [1, "s"],
];

// formatTTL reads a remaining expiry at a glance: 90061 → "1d 1h 1m".
export function formatTTL(seconds: number): string {
  if (seconds <= 0) return "0s";
  const parts: string[] = [];
  let left = Math.floor(seconds);
  for (const [size, unit] of STEPS) {
    if (left < size) continue;
    parts.push(`${Math.floor(left / size)}${unit}`);
    left %= size;
    if (parts.length === 3) break;
  }
  return parts.join(" ");
}
