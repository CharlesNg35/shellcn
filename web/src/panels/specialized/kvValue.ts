export interface KVKeyRef {
  key: string;
  keyEncoding?: string;
  label?: string;
}

export function keyLabel(entry: KVKeyRef): string {
  return entry.label ?? entry.key;
}

// A key that is not text travels encoded; the encoding goes with it so the
// server addresses the exact bytes.
export function keyParams(
  keyParam: string,
  entry: KVKeyRef,
): Record<string, string> {
  return entry.keyEncoding
    ? { [keyParam]: entry.key, keyEncoding: entry.keyEncoding }
    : { [keyParam]: entry.key };
}

const BYTES_PER_LINE = 16;

export function hexDump(base64: string): string {
  const raw = atob(base64);
  const lines: string[] = [];
  for (let offset = 0; offset < raw.length; offset += BYTES_PER_LINE) {
    const chunk = raw.slice(offset, offset + BYTES_PER_LINE);
    const hex = [...chunk]
      .map((c) => c.charCodeAt(0).toString(16).padStart(2, "0"))
      .join(" ");
    const ascii = [...chunk]
      .map((c) => {
        const code = c.charCodeAt(0);
        return code >= 0x20 && code < 0x7f ? c : ".";
      })
      .join("");
    lines.push(
      `${offset.toString(16).padStart(8, "0")}  ${hex.padEnd(BYTES_PER_LINE * 3 - 1)}  ${ascii}`,
    );
  }
  return lines.join("\n");
}

// Every type but a plain string is edited as JSON, so a typo is caught here
// instead of being written over the stored value.
export function structuredValueError(
  type: string,
  text: string,
): string | null {
  if (type === "string") return null;
  try {
    JSON.parse(text);
    return null;
  } catch (e) {
    return `The ${type} value is not valid JSON: ${(e as Error).message}`;
  }
}
