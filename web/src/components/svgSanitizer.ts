let purifier: Promise<typeof import("dompurify").default> | undefined;

// Sanitizes raw inline SVG (svg profile only: no HTML/MathML, scripts or event
// handlers). DOMPurify loads on the first manifest SVG, not on first paint.
export async function sanitizeSvg(markup: string): Promise<string> {
  purifier ??= import("dompurify").then((m) => m.default);
  const DOMPurify = await purifier;
  return DOMPurify.sanitize(markup, {
    USE_PROFILES: { svg: true, svgFilters: true },
  });
}
