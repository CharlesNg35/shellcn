import { describe, expect, it } from "vitest";
import { balancedColumns } from "./useBalancedGrid";

describe("balancedColumns", () => {
  it.each([
    [6, 1200, 6],
    [6, 900, 3],
    [6, 520, 3],
    [6, 500, 2],
    [6, 340, 2],
    [5, 900, 5],
    [7, 900, 4],
    [4, 2000, 4],
    [1, 100, 1],
  ])("%i tiles in %ipx → %i columns", (count, width, cols) => {
    expect(balancedColumns(count, width, 160, 12)).toBe(cols);
  });
});
