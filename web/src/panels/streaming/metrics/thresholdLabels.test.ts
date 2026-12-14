import { describe, expect, it } from "vitest";
import {
  overlaps,
  placeLabel,
  seriesCrosses,
  thresholdText,
  usageOfLimit,
  type Box,
} from "./thresholdLabels";

const MiB = 1024 * 1024;

describe("thresholdText", () => {
  it("names the level, the value and the share of a limit", () => {
    expect(
      thresholdText({ level: "warn", value: 51.2 * MiB, percent: 80 }, "bytes"),
    ).toBe("Warning, 51.2 MiB (80% of limit)");
    expect(thresholdText({ level: "critical", value: 95 }, "%")).toBe(
      "Critical, 95%",
    );
  });

  it("names the series when the chart shows others", () => {
    expect(thresholdText({ level: "critical", value: 90 }, "%", "CPU")).toBe(
      "CPU critical, 90%",
    );
  });
});

describe("usageOfLimit", () => {
  it("reads a value against its limit", () => {
    expect(usageOfLimit(57.7 * MiB, 64 * MiB, "bytes")).toBe(
      "57.7 MiB of 64.0 MiB (90%)",
    );
    expect(usageOfLimit(0.5 * MiB, 64 * MiB, "bytes")).toBe(
      "512.0 KiB of 64.0 MiB (0.8%)",
    );
    expect(usageOfLimit(null, 64 * MiB, "bytes")).toBe("— of 64.0 MiB");
  });
});

describe("placeLabel", () => {
  const plot = { left: 0, top: 0, width: 400, height: 200 };
  const size = { w: 100, h: 10 };

  it("puts the label above the line at the right when that is free", () => {
    expect(placeLabel(100, size, plot, 2, () => 0)).toEqual({
      x: 298,
      y: 88,
      w: 100,
      h: 10,
    });
  });

  it("moves below, then to the left, away from what is drawn there", () => {
    const blocked: Box[] = [{ x: 250, y: 80, w: 150, h: 40 }];
    const at = placeLabel(100, size, plot, 2, (b) =>
      blocked.some((o) => overlaps(o, b)) ? 1 : 0,
    );
    expect(at).toMatchObject({ x: 2, y: 88 });
  });

  it("stays inside the plot near its top edge", () => {
    expect(placeLabel(5, size, plot, 2, () => 0).y).toBe(7);
  });

  it("takes the least covered spot when none is free", () => {
    const data: Box = { x: 300, y: 0, w: 100, h: 200 };
    const line: Box = { x: 0, y: 112, w: 400, h: 2 };
    const at = placeLabel(
      5,
      size,
      plot,
      2,
      (b) => (overlaps(data, b) ? 2 : 0) + (overlaps(line, b) ? 1 : 0),
    );
    expect(at).toMatchObject({ x: 2, y: 7 });
  });
});

describe("seriesCrosses", () => {
  const box = { x: 100, y: 50, w: 50, h: 10 };

  it("sees a line passing through the box", () => {
    expect(seriesCrosses([90, 120, 160], [55, 55, 55], box)).toBe(true);
    expect(seriesCrosses([90, 120, 160], [90, 90, 90], box)).toBe(false);
  });

  it("sees a steep segment between samples on either side", () => {
    expect(seriesCrosses([90, 160], [0, 120], box)).toBe(true);
  });

  it("counts a filled series' area and its dots' radius", () => {
    expect(seriesCrosses([90, 160], [80, 80], box)).toBe(false);
    expect(seriesCrosses([90, 160], [80, 80], box, { filled: true })).toBe(
      false,
    );
    expect(seriesCrosses([90, 160], [40, 40], box, { filled: true })).toBe(
      true,
    );
    expect(seriesCrosses([153], [55], box)).toBe(false);
    expect(seriesCrosses([153], [55], box, { pad: 3 })).toBe(true);
  });

  it("ignores gaps", () => {
    expect(seriesCrosses([90, 120, 160], [null, null, null], box)).toBe(false);
  });
});
