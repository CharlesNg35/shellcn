import { describe, expect, it } from "vitest";
import {
  buildSqlSchema,
  darkPalette,
  darkTokens,
  lightPalette,
  lightTokens,
} from "./codemirror";

describe("buildSqlSchema", () => {
  it("groups columns under their table and schema for context-aware completion", () => {
    const schema = buildSqlSchema([
      { label: "public", type: "namespace", detail: "schema" },
      { label: "users", type: "table", detail: "public" },
      { label: "id", type: "property", detail: "public.users" },
      { label: "email", type: "property", detail: "public.users" },
      { label: "SELECT", type: "keyword" },
    ]);
    // Unqualified table -> columns (for `users.` completion).
    expect(schema.users).toEqual(["id", "email"]);
    // Schema -> table -> columns (for `public.users.` completion).
    expect(schema.public).toEqual({ users: ["id", "email"] });
  });

  it("ignores non-relational catalog entries", () => {
    const schema = buildSqlSchema([{ label: "SELECT", type: "keyword" }]);
    expect(Object.keys(schema)).toHaveLength(0);
  });
});

type RGB = [number, number, number];

function parse(color: string): { rgb: RGB; alpha: number } {
  const hex = /^#([0-9a-f]{6})$/i.exec(color);
  if (hex) {
    const n = parseInt(hex[1], 16);
    return { rgb: [(n >> 16) & 255, (n >> 8) & 255, n & 255], alpha: 1 };
  }
  const m = /^rgba\((\d+), (\d+), (\d+), ([\d.]+)\)$/.exec(color);
  if (!m) throw new Error(`unparsed color ${color}`);
  return { rgb: [+m[1], +m[2], +m[3]], alpha: +m[4] };
}

function paint(base: string, layers: string[]): RGB {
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

function contrast(a: RGB, b: RGB): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

describe("editor colors", () => {
  const schemes = [
    { name: "light", palette: lightPalette, tokens: lightTokens },
    { name: "dark", palette: darkPalette, tokens: darkTokens },
  ];

  it.each(schemes)(
    "keeps every $name token at 4.5:1 on every layer painted under text",
    ({ palette: p, tokens }) => {
      const underlays = [
        [],
        [p.activeLine],
        [p.selection],
        [p.selectionFocused],
        [p.activeLine, p.selectionFocused],
        [p.matchingBracket],
        [p.activeLine, p.matchingBracket],
      ];
      const failures: string[] = [];
      for (const under of underlays) {
        for (const mark of [[], [p.searchMatch], [p.searchMatchSelected]]) {
          const bg = paint(p.background, [...under, ...mark]);
          for (const [token, color] of Object.entries({
            ...tokens,
            foreground: p.foreground,
          })) {
            const ratio = contrast(parse(color).rgb, bg);
            if (ratio < 4.5) {
              failures.push(
                `${token} ${ratio.toFixed(2)} on ${[...under, ...mark].join(" + ") || "base"}`,
              );
            }
          }
        }
      }
      expect(failures).toEqual([]);
    },
  );

  it.each(schemes)("keeps $name gutter numbers readable", ({ palette: p }) => {
    expect(
      contrast(parse(p.gutterForeground).rgb, paint(p.background, [])),
    ).toBeGreaterThanOrEqual(4.5);
    expect(
      contrast(
        parse(p.activeLineGutterForeground).rgb,
        paint(p.background, [p.activeLineGutterBackground]),
      ),
    ).toBeGreaterThanOrEqual(4.5);
  });
});
