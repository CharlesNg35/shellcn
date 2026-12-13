// WCAG 2 contrast for colour tests: hex or rgba() layers composited in order.
export type RGB = [number, number, number];

export function parse(color: string): { rgb: RGB; alpha: number } {
  const hex = /^#([0-9a-f]{6})$/i.exec(color);
  if (hex) {
    const n = parseInt(hex[1], 16);
    return { rgb: [(n >> 16) & 255, (n >> 8) & 255, n & 255], alpha: 1 };
  }
  const m = /^rgba\((\d+), (\d+), (\d+), ([\d.]+)\)$/.exec(color);
  if (!m) throw new Error(`unparsed color ${color}`);
  return { rgb: [+m[1], +m[2], +m[3]], alpha: +m[4] };
}

export function paint(base: string, layers: string[]): RGB {
  return layers.reduce<RGB>((under, layer) => {
    const { rgb, alpha } = parse(layer);
    return rgb.map((c, i) => c * alpha + under[i] * (1 - alpha)) as RGB;
  }, parse(base).rgb);
}

function luminance(rgb: RGB): number {
  const [r, g, b] = rgb.map((v) => {
    const c = v / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

export function contrast(a: RGB, b: RGB): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}
