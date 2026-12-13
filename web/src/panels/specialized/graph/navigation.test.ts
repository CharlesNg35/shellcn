import { describe, expect, it } from "vitest";
import {
  fullyOnScreen,
  nearestInDirection,
  bestOnScreen,
  visibleFraction,
  partlyOnScreen,
  type Box,
} from "./navigation";

const box = (id: string, x: number, y: number): Box => ({
  id,
  x,
  y,
  width: 100,
  height: 50,
});

describe("nearestInDirection", () => {
  const centre = box("c", 0, 0);
  const grid = [
    centre,
    box("right", 200, 0),
    box("farRight", 400, 0),
    box("below", 0, 150),
    box("diagonal", 150, 120),
    box("left", -200, 10),
  ];

  it("moves along the arrow to the closest node ahead", () => {
    expect(nearestInDirection(centre, grid, "right")).toBe("right");
    expect(nearestInDirection(centre, grid, "down")).toBe("below");
    expect(nearestInDirection(centre, grid, "left")).toBe("left");
  });

  it("prefers a node in line over a nearer one off to the side", () => {
    const from = box("from", 0, 0);
    const boxes = [from, box("side", 60, 90), box("inLine", 160, 0)];
    expect(nearestInDirection(from, boxes, "right")).toBe("inLine");
  });

  it("returns null at the edge of the graph", () => {
    expect(nearestInDirection(centre, grid, "up")).toBeNull();
    expect(nearestInDirection(centre, [centre], "right")).toBeNull();
  });
});

describe("on-screen helpers", () => {
  const screen = { x: 0, y: 0, zoom: 1, width: 300, height: 100 };
  const left: Box = { id: "left", x: 0, y: 0, width: 100, height: 50 };
  const edge: Box = { id: "edge", x: 250, y: 0, width: 100, height: 50 };
  const away: Box = { id: "away", x: 900, y: 0, width: 100, height: 50 };

  it("tells a node fully on screen from one only partly on it", () => {
    expect(fullyOnScreen(left, screen)).toBe(true);
    expect(fullyOnScreen(edge, screen)).toBe(false);
    expect(partlyOnScreen(edge, screen)).toBe(true);
    expect(partlyOnScreen(away, screen)).toBe(false);
  });

  it("follows the viewport's pan and zoom", () => {
    const panned = { ...screen, x: -850 };
    expect(partlyOnScreen(away, panned)).toBe(true);
    expect(partlyOnScreen(left, panned)).toBe(false);
    expect(fullyOnScreen(edge, { ...screen, zoom: 0.5 })).toBe(true);
  });

  it("measures how much of a node is visible, net of overlays", () => {
    expect(visibleFraction(left, screen)).toBe(1);
    expect(visibleFraction(edge, screen)).toBeCloseTo(0.5);
    const minimap = { left: 50, top: 0, right: 300, bottom: 100 };
    expect(
      visibleFraction(left, { ...screen, occluded: [minimap] }),
    ).toBeCloseTo(0.5);
  });

  it("hands over to the most visible, most central node", () => {
    const centre: Box = { id: "centre", x: 100, y: 25, width: 100, height: 50 };
    expect(bestOnScreen([left, edge, centre, away], screen)).toBe("centre");
    expect(bestOnScreen([edge, left], screen)).toBe("left");
    const minimap = { left: 0, top: 0, right: 120, bottom: 100 };
    expect(
      bestOnScreen([left, centre], { ...screen, occluded: [minimap] }),
    ).toBe("centre");
    expect(bestOnScreen([away], screen)).toBeNull();
  });
});
