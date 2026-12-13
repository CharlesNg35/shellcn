// Both sides are trimmed and NFC-normalized so a name with edge spaces or a
// decomposed accent can still be typed.
const canonical = (s: string) => s.trim().normalize("NFC");

export function phraseMatches(typed: string, phrase: string): boolean {
  return !phrase || canonical(typed) === canonical(phrase);
}
