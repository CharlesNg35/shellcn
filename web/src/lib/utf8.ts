// utf8Length counts the bytes a string takes as UTF-8 without encoding it,
// stopping early once stopAt is reached. A lone surrogate counts as the
// three-byte U+FFFD an encoder would write.
export function utf8Length(text: string, stopAt = Infinity): number {
  let bytes = 0;
  for (let i = 0; i < text.length && bytes < stopAt; i++) {
    const code = text.charCodeAt(i);
    if (code < 0x80) bytes += 1;
    else if (code < 0x800) bytes += 2;
    else if (
      code >= 0xd800 &&
      code <= 0xdbff &&
      i + 1 < text.length &&
      (text.charCodeAt(i + 1) & 0xfc00) === 0xdc00
    ) {
      bytes += 4;
      i++;
    } else bytes += 3;
  }
  return bytes;
}
