let purifier: Promise<typeof import("dompurify").default> | undefined;

// Sanitizes raw inline SVG (svg profile only: no HTML/MathML, scripts or event
// handlers). DOMPurify loads on the first manifest SVG, not on first paint.
export async function sanitizeSvg(markup: string): Promise<string> {
  // A failed chunk load is not cached, so the next SVG icon retries it.
  purifier ??= import("dompurify").then(
    (m) => m.default,
    (err: unknown) => {
      purifier = undefined;
      throw err;
    },
  );
  const DOMPurify = await purifier;
  return DOMPurify.sanitize(markup, {
    USE_PROFILES: { svg: true, svgFilters: true },
  });
}
