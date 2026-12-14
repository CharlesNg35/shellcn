// Compared as the gateway compares: control and format characters (a
// zero-width space) removed, NFC-normalized, trimmed, case kept.
const canonical = (s: string) =>
  s
    .replace(/[\p{Cc}\p{Cf}]/gu, "")
    .normalize("NFC")
    .trim();

export function phraseMatches(typed: string, phrase: string): boolean {
  return !phrase || canonical(typed) === canonical(phrase);
}
