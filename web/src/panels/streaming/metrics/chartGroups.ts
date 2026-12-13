import type { MetricSeries } from "@/types/projection";
import { seriesColor } from "./chartTheme";
import type { ChartLine } from "./TimeSeriesChart.vue";
import { unitKind } from "./units";

export interface ChartGroup {
  key: string;
  title: string;
  unit?: string;
  lines: ChartLine[];
}

const UNIT_TITLES: Record<string, string> = {
  percent: "Usage",
  rate: "Throughput",
  bytes: "Size",
  seconds: "Duration",
};

// One chart per declared group, or per unit for series without a group, so a
// byte rate never flattens a percentage. Colours follow declaration order.
export function chartGroups(series: MetricSeries[]): ChartGroup[] {
  const groups = new Map<string, ChartGroup>();
  series.forEach((s, i) => {
    const key = s.group
      ? `group:${s.group}`
      : `unit:${unitKind(s.unit)}:${s.unit ?? ""}`;
    let group = groups.get(key);
    if (!group) {
      group = { key, title: s.group ?? "", unit: s.unit, lines: [] };
      groups.set(key, group);
    }
    group.lines.push({
      key: s.key,
      label: s.label ?? s.key,
      color: seriesColor(i),
      warnAt: s.warnAt,
      criticalAt: s.criticalAt,
    });
  });
  for (const group of groups.values()) {
    if (group.title) continue;
    group.title =
      group.lines.length === 1
        ? group.lines[0].label
        : (UNIT_TITLES[unitKind(group.unit)] ?? group.unit ?? "Values");
  }
  return [...groups.values()];
}
