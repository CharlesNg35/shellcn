import { describe, expect, it } from "vitest";
import css from "./style.css?raw";
import {
  lightHealthyColor,
  lightThresholdColor,
  thresholdLabelColor,
} from "./panels/streaming/metrics/units";
import { contrast, paint, parse } from "./test/contrast";

function token(block: string, name: string): string {
  const m = new RegExp(`--p-${name}:\\s*(#[0-9a-f]{6})`, "i").exec(block);
  if (!m) throw new Error(`missing --p-${name}`);
  return m[1];
}

const root = css.slice(css.indexOf(":root {"), css.indexOf(".dark {"));
const dark = css.slice(css.indexOf(".dark {"));
const surface = (n: number) => token(root, `surface-${n}`);
const primary = (n: number) => token(root, `primary-${n}`);

function tint(color: string, alpha: number): string {
  const [r, g, b] = parse(color).rgb;
  return `rgba(${r}, ${g}, ${b}, ${alpha})`;
}

// Every surface a row, item or control paints under its muted text at rest,
// on hover, on focus or when selected.
const schemes = [
  {
    name: "light",
    muted: token(root, "text-muted-color"),
    surfaces: [
      [surface(0)],
      [surface(50)],
      [surface(100)],
      [surface(200)],
      [primary(50)],
      [primary(100)],
    ],
  },
  {
    name: "dark",
    muted: token(dark, "text-muted-color"),
    surfaces: [
      [surface(950)],
      [surface(900)],
      [surface(800)],
      [surface(700)],
      [surface(950), tint(primary(500), 0.1)],
      [surface(950), tint(primary(500), 0.2)],
    ],
  },
];

describe("muted text token", () => {
  it.each(schemes)(
    "keeps 4.5:1 on every $name hover, focus and selected surface",
    ({ muted, surfaces }) => {
      const failures = surfaces
        .map(([base, ...layers]) => ({
          on: [base, ...layers].join(" + "),
          ratio: contrast(parse(muted).rgb, paint(base, layers)),
        }))
        .filter((s) => s.ratio < 4.5)
        .map((s) => `${s.ratio.toFixed(2)} on ${s.on}`);
      expect(failures).toEqual([]);
    },
  );
});

describe("inline link colour", () => {
  it.each([
    ["light", primary(600), [surface(0), surface(50)]],
    ["dark", primary(400), [surface(900), surface(950)]],
  ] as const)("keeps 4.5:1 on %s panels", (_, link, grounds) => {
    for (const ground of grounds) {
      expect(
        contrast(parse(link).rgb, parse(ground).rgb),
      ).toBeGreaterThanOrEqual(4.5);
    }
  });
});

describe("gauge arcs and level captions on light panels", () => {
  const amber700 = "#b45309";
  it.each([
    ["healthy", lightHealthyColor],
    ["warn", lightThresholdColor.warn!],
    ["critical", lightThresholdColor.critical!],
  ])("the %s arc keeps 3:1", (_, arc) => {
    expect(
      contrast(parse(arc).rgb, parse(surface(0)).rgb),
    ).toBeGreaterThanOrEqual(3);
  });

  it("the High caption keeps 4.5:1", () => {
    expect(
      contrast(parse(amber700).rgb, parse(surface(0)).rgb),
    ).toBeGreaterThanOrEqual(4.5);
  });
});

describe("chart threshold labels", () => {
  const grounds = {
    light: [surface(0), surface(50)],
    dark: [surface(950), surface(900)],
  };
  it.each(
    (["light", "dark"] as const).flatMap((theme) =>
      (["warn", "critical"] as const).flatMap((level) =>
        grounds[theme].map((ground) => [theme, level, ground] as const),
      ),
    ),
  )("%s %s text keeps 4.5:1 on %s", (theme, level, ground) => {
    expect(
      contrast(
        parse(thresholdLabelColor[theme][level]!).rgb,
        parse(ground).rgb,
      ),
    ).toBeGreaterThanOrEqual(4.5);
  });
});
