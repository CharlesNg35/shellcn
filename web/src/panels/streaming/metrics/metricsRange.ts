import { useLocalStorage } from "@vueuse/core";
import { inject, provide, type InjectionKey, type Ref } from "vue";

export const METRIC_RANGES = [
  { label: "1m", value: 60_000, title: "Last minute" },
  { label: "5m", value: 300_000, title: "Last 5 minutes" },
  { label: "15m", value: 900_000, title: "Last 15 minutes" },
  { label: "1h", value: 3_600_000, title: "Last hour" },
];

export function rangeLabel(value: number): string {
  return METRIC_RANGES.find((r) => r.value === value)?.label ?? "";
}

interface SharedMetricsView {
  range: Ref<number>;
  // Charts with the same key follow each other's crosshair.
  syncKey: string;
}

const sharedKey: InjectionKey<SharedMetricsView> = Symbol("metricsView");
let sequence = 0;

function storedRange(): Ref<number> {
  return useLocalStorage("shellcn.metrics.range", 300_000);
}

// A dashboard shares one time range and one crosshair across its metrics
// panels, and shows the range picker once for all of them.
export function provideSharedMetricsView(): SharedMetricsView {
  sequence += 1;
  const view = { range: storedRange(), syncKey: `metrics-view-${sequence}` };
  provide(sharedKey, view);
  return view;
}

// The panel's range and crosshair key, and whether a surrounding view owns
// the range picker. A lone panel keeps its own crosshair group.
export function useMetricsView(): SharedMetricsView & { shared: boolean } {
  const shared = inject(sharedKey, null);
  if (shared) return { ...shared, shared: true };
  sequence += 1;
  return {
    range: storedRange(),
    syncKey: `metrics-panel-${sequence}`,
    shared: false,
  };
}
