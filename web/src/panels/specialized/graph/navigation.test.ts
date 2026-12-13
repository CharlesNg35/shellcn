import { describe, expect, it } from "vitest";
import {
  fullyOnScreen,
  nearestInDirection,
  nearestOnScreen,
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

  it("picks the nearest node fully on screen, then one partly on it", () => {
    expect(nearestOnScreen(away, [left, edge, away], screen)).toBe("left");
    const tight = { ...screen, width: 120 };
    expect(nearestOnScreen(away, [edge, away], tight)).toBe(null);
    expect(nearestOnScreen(away, [edge, away], { ...screen, width: 260 })).toBe(
      "edge",
    );
  });
});
