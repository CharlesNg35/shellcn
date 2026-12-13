import { describe, expect, it } from "vitest";
import {
  buildSqlSchema,
  darkPalette,
  darkTokens,
  lightPalette,
  lightTokens,
  markLayers,
} from "./codemirror";
import { contrast, paint, parse } from "./test/contrast";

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
        ...(["error", "executed"] as const).flatMap((kind) => {
          const line = markLayers[`${kind}Line`];
          const mark = markLayers[`${kind}Mark`];
          return [
            [line],
            [mark],
            [line, mark],
            [p.selectionFocused, line, mark],
            [p.activeLine, p.selectionFocused, mark],
            [p.activeLine, p.selectionFocused, line, mark],
          ];
        }),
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

  it.each(schemes)(
    "marks the $name executed line with a rail at 3:1 on every layer",
    ({ palette: p }) => {
      const line = markLayers.executedLine;
      for (const under of [
        [line],
        [p.activeLine, line],
        [p.selectionFocused, line],
        [p.activeLine, p.selectionFocused, line],
      ]) {
        expect(
          contrast(parse(p.executedRail).rgb, paint(p.background, under)),
        ).toBeGreaterThanOrEqual(3);
      }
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
