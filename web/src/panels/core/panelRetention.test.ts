import { describe, expect, it } from "vitest";
import { PanelType } from "@/types/projection";
import { isRebuildablePanel } from "./panelRetention";

describe("isRebuildablePanel", () => {
  it("lets server-backed views go and keeps live sessions and input", () => {
    expect(isRebuildablePanel(PanelType.Table, {})).toBe(true);
    expect(isRebuildablePanel(PanelType.Metrics, {})).toBe(true);
    expect(isRebuildablePanel(PanelType.Terminal, {})).toBe(false);
    expect(isRebuildablePanel(PanelType.Form, {})).toBe(false);
    expect(isRebuildablePanel(PanelType.TaskProgress, {})).toBe(false);
  });

  it("judges a dashboard or split by every panel it holds", () => {
    const charts = {
      cells: [
        { key: "a", panel: PanelType.Metrics },
        { key: "b", panel: PanelType.ObjectDetail },
      ],
    };
    expect(isRebuildablePanel(PanelType.Dashboard, charts)).toBe(true);
    const withShell = {
      panels: [
        { key: "a", panel: PanelType.Table },
        { key: "b", panel: PanelType.Terminal },
      ],
    };
    expect(isRebuildablePanel(PanelType.Split, withShell)).toBe(false);
  });
});
