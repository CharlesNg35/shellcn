// Why a new name for an entry would be refused, or "" when it is fine.
export function nameProblem(name: string, taken: readonly string[]): string {
  const trimmed = name.trim();
  if (!trimmed) return "";
  if (trimmed === "." || trimmed === "..") return `"${trimmed}" is reserved.`;
  if (trimmed.includes("/")) return "Names cannot contain “/”.";
  if (trimmed.includes("\0")) return "Names cannot contain a null character.";
  if (new TextEncoder().encode(trimmed).length > 255)
    return "Names are limited to 255 bytes.";
  if (taken.includes(trimmed)) return `“${trimmed}” already exists here.`;
  return "";
}

// The part of a file name a rename should select: the stem, so typing keeps
// the extension. Dotfiles and folders select the whole name.
export function stemRange(name: string, isDir: boolean): [number, number] {
  const dot = name.lastIndexOf(".");
  return isDir || dot <= 0 ? [0, name.length] : [0, dot];
}

const DOUBLE_EXTENSIONS = [".tar.gz", ".tar.bz2", ".tar.xz", ".tar.zst"];

// The name a kept copy gets: "report (2).pdf", "archive (2).tar.gz",
// ".env (2)". The suffix goes before the extension so the type survives.
export function copyName(name: string, n: number): string {
  const lower = name.toLowerCase();
  const double = DOUBLE_EXTENSIONS.find(
    (ext) => lower.endsWith(ext) && lower.length > ext.length,
  );
  const dot = double ? name.length - double.length : name.lastIndexOf(".");
  if (dot <= 0) return `${name} (${n})`;
  return `${name.slice(0, dot)} (${n})${name.slice(dot)}`;
}
