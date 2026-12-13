import { describe, expect, it } from "vitest";
import { nearestInDirection, type Box } from "./navigation";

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
