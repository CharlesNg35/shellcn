import { describe, expect, it } from "vitest";
import {
  PaletteGroup,
  scoreItem,
  searchPalette,
  type PaletteItem,
} from "./paletteSearch";

const item = (
  label: string,
  group: PaletteItem["group"] = PaletteGroup.Connections,
  extra: Partial<PaletteItem> = {},
): PaletteItem => ({ id: label, label, group, run: () => {}, ...extra });

describe("paletteSearch", () => {
  it("requires every term and ranks prefixes above infixes", () => {
    expect(scoreItem(item("prod-db"), "prod db")).toBeGreaterThan(0);
    expect(scoreItem(item("prod-db"), "prod mysql")).toBe(0);
    expect(scoreItem(item("prod-db"), "prod")).toBeGreaterThan(
      scoreItem(item("my-prod"), "prod"),
    );
    expect(scoreItem(item("my-prod"), "prod")).toBeGreaterThan(
      scoreItem(item("x", undefined, { detail: "prod" }), "prod"),
    );
  });

  it("boosts favourites and groups results in a stable order", () => {
    const sections = searchPalette(
      [
        item("Open settings", PaletteGroup.Commands),
        item("alpha"),
        item("alpine", PaletteGroup.Connections, { boost: 3 }),
      ],
      "al",
    );
    expect(sections.map((s) => s.group)).toEqual([PaletteGroup.Connections]);
    expect(sections[0]!.items.map((i) => i.label)).toEqual(["alpine", "alpha"]);
  });

  it("leads with the group holding the best hit for a query", () => {
    const sections = searchPalette(
      [
        item("Session settings view", PaletteGroup.Navigate, {
          keywords: "settings",
        }),
        item("Open settings", PaletteGroup.Commands),
        item("Edit web…", PaletteGroup.Commands, { keywords: "settings" }),
      ],
      "open settings",
    );
    expect(sections[0]!.items[0]!.label).toBe("Open settings");
    expect(
      searchPalette(
        [item("a", PaletteGroup.Commands), item("b", PaletteGroup.Navigate)],
        "",
      ).map((s) => s.group),
    ).toEqual([PaletteGroup.Navigate, PaletteGroup.Commands]);
  });

  it("caps each group", () => {
    const items = Array.from({ length: 30 }, (_, i) => item(`conn-${i}`));
    expect(searchPalette(items, "conn", 5)[0]!.items).toHaveLength(5);
  });
});
