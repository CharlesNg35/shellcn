export interface RegexScan {
  pattern: string;
  flags: string;
  lines: string[];
}

// Runs the pattern over every line the way the search addon does: all matches,
// stepping past empty ones so a zero-width pattern cannot loop forever.
export function scanLines({ pattern, flags, lines }: RegexScan): number {
  const re = new RegExp(pattern, flags.includes("g") ? flags : `${flags}g`);
  let count = 0;
  for (const line of lines) {
    re.lastIndex = 0;
    let match: RegExpExecArray | null;
    while ((match = re.exec(line))) {
      count += 1;
      if (match[0] === "") re.lastIndex += 1;
    }
  }
  return count;
}
