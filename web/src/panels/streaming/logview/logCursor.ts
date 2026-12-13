// Starts a line carrying the source's resume cursor; it mirrors the SDK's
// LogCursorMark. Such a line is never shown.
const CURSOR_MARK = "\u001d";

// Removes cursor lines from a frame of whole lines and returns the newest
// cursor among them.
export function takeCursor(frame: string): { frame: string; cursor?: string } {
  if (!frame.includes(CURSOR_MARK)) return { frame };
  let cursor: string | undefined;
  const kept: string[] = [];
  for (const line of frame.split("\n")) {
    if (line.startsWith(CURSOR_MARK)) {
      const value = line.slice(1).replace(/\r$/, "");
      if (value) cursor = value;
    } else kept.push(line);
  }
  return { frame: kept.join("\n"), cursor };
}
