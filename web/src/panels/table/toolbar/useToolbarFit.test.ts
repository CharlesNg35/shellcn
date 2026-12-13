import { describe, expect, it } from "vitest";
import { toolbarTier } from "./useToolbarFit";

describe("toolbarTier", () => {
  it("keeps everything labelled with room to spare", () => {
    expect(toolbarTier(1200, 250, true)).toEqual({
      tier: "full",
      showTotal: true,
      foldPrimary: false,
    });
  });

  it("drops the total, then labels, then folds secondary controls into a menu", () => {
    expect(toolbarTier(800, 250, true)).toMatchObject({
      tier: "full",
      showTotal: false,
    });
    expect(toolbarTier(640, 250, true).tier).toBe("icons");
    // A 1024 px window leaves the containers list about 510 px.
    expect(toolbarTier(510, 250, true)).toEqual({
      tier: "more",
      showTotal: false,
      foldPrimary: false,
    });
  });

  it("folds primary actions to icons only when even the menu does not fit", () => {
    expect(toolbarTier(420, 250, true).foldPrimary).toBe(true);
  });

  it("stays labelled before the toolbar is measured", () => {
    expect(toolbarTier(0, 0, true).tier).toBe("full");
  });
});
