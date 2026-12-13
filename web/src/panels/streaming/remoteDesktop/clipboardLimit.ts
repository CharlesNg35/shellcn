// The gateway carries at most 1 MiB of clipboard text each way (UTF-8, with
// CRLF line ends and a NUL on the wire) and cuts a longer remote copy to it.
export const CLIPBOARD_LIMIT_BYTES = 1 << 20;
export const CLIPBOARD_LIMIT_LABEL = "1 MiB";

function utf8Length(text: string, stopAt: number): number {
  let bytes = 0;
  for (let i = 0; i < text.length && bytes < stopAt; i++) {
    const unit = text.charCodeAt(i);
    if (unit < 0x80) bytes += 1;
    else if (unit < 0x800) bytes += 2;
    else if (unit >= 0xd800 && unit <= 0xdbff) {
      bytes += 4;
      i++;
    } else bytes += 3;
  }
  return bytes;
}

// Whether text is too long to send: on the wire each line end grows to CRLF
// and a NUL closes it.
export function tooLargeToSend(text: string): boolean {
  if (text.length > CLIPBOARD_LIMIT_BYTES) return true;
  const newlines = text.split("\n").length - 1;
  return (
    utf8Length(text, CLIPBOARD_LIMIT_BYTES + 1) + newlines + 1 >
    CLIPBOARD_LIMIT_BYTES
  );
}

// Whether a remote copy reached the limit, so it was cut on the way.
export function reachedLimit(text: string): boolean {
  return utf8Length(text, CLIPBOARD_LIMIT_BYTES) >= CLIPBOARD_LIMIT_BYTES - 3;
}
