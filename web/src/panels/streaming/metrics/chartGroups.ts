import type { MetricSeries } from "@/types/projection";
import { seriesColor } from "./chartTheme";
import type { ChartLine } from "./TimeSeriesChart.vue";
import { hasThreshold, unitKind } from "./units";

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

function thresholdsOf(
  s: MetricSeries,
  base: (key: string) => number | undefined,
): Pick<ChartLine, "warnAt" | "criticalAt" | "limit"> {
  if (!s.thresholdOf) return { warnAt: s.warnAt, criticalAt: s.criticalAt };
  const of = base(s.thresholdOf);
  if (of === undefined || !Number.isFinite(of) || of <= 0) return {};
  const scale = (pct?: number) =>
    hasThreshold(pct) ? (of * pct) / 100 : undefined;
  return {
    warnAt: scale(s.warnAt),
    criticalAt: scale(s.criticalAt),
    limit: { value: of, warnPct: s.warnAt, criticalPct: s.criticalAt },
  };
}

// One chart per declared group, or per unit for series without a group, so a
// byte rate never flattens a percentage. Colours follow declaration order.
// `base` reads the newest sample, for thresholds relative to one of its fields.
export function chartGroups(
  series: MetricSeries[],
  base: (key: string) => number | undefined = () => undefined,
): ChartGroup[] {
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
      ...thresholdsOf(s, base),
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
