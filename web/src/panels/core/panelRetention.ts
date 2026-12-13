import {
  PanelType,
  type DashboardPanelConfig,
  type SplitPanelConfig,
} from "@/types/projection";

// Panels that rebuild everything they show from the server when mounted again.
// Hidden ones can be destroyed to free memory; every other panel holds state a
// user would lose (a shell, unsaved input, a running task) and is kept.
const REBUILDABLE = new Set<string>([
  PanelType.Table,
  PanelType.Metrics,
  PanelType.LogStream,
  PanelType.ObjectDetail,
  PanelType.Timeline,
  PanelType.Graph,
  PanelType.Trace,
  PanelType.Diff,
  PanelType.Document,
]);

interface PanelLike {
  panel: string;
  config?: Record<string, unknown>;
}

export function isRebuildablePanel(
  type: string,
  config: Record<string, unknown> | undefined,
): boolean {
  if (REBUILDABLE.has(type)) return true;
  const children = childPanels(type, config);
  return (
    children !== null &&
    children.every((c) => isRebuildablePanel(c.panel, c.config))
  );
}

function childPanels(
  type: string,
  config: Record<string, unknown> | undefined,
): PanelLike[] | null {
  if (type === PanelType.Dashboard) {
    return (config as DashboardPanelConfig | undefined)?.cells ?? [];
  }
  if (type === PanelType.Split) {
    return (config as SplitPanelConfig | undefined)?.panels ?? [];
  }
  return null;
}
