import type { Terminal } from "@xterm/xterm";

// Logical lines of the scrollback: a soft-wrapped row is joined to the row it
// continues, keeping the spaces at the wrap point.
export function bufferLines(t: Terminal): string[] {
  const buffer = t.buffer.active;
  const lines: string[] = [];
  for (let i = 0; i < buffer.length; i += 1) {
    const line = buffer.getLine(i);
    if (!line) continue;
    const continued = buffer.getLine(i + 1)?.isWrapped === true;
    const text = line.translateToString(!continued);
    if (line.isWrapped && lines.length) lines[lines.length - 1] += text;
    else lines.push(text);
  }
  return lines;
}

export function terminalTranscript(t: Terminal): string {
  const lines = bufferLines(t);
  while (lines.length && lines[lines.length - 1] === "") lines.pop();
  return lines.length ? `${lines.join("\n")}\n` : "";
}
