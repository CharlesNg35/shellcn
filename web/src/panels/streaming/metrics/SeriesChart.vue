<script setup lang="ts">
import { computed, ref } from "vue";
import type { ChartData, ChartDataset, ChartOptions } from "chart.js";
import { useTheme } from "@/composables/useTheme";
import { seriesColor, fade, axisStyle } from "./chartTheme";
import { useChart } from "./useChart";
import {
  formatMetricText,
  hasThreshold,
  thresholdColor,
  unitKind,
} from "./units";
import type { ChartSeries, SeriesPoint } from "./seriesBuffer";

const props = defineProps<{
  series: ChartSeries[];
  // The visible window in unix milliseconds.
  from: number;
  to: number;
}>();

const { isDark } = useTheme();

// One y axis per distinct unit (at most two: left and right), so bytes/s and
// percentages never share a scale.
const axisUnits = computed(() => {
  const units: (string | undefined)[] = [];
  for (const s of props.series) {
    if (!units.includes(s.unit)) units.push(s.unit);
  }
  return units.slice(0, 2);
});

function axisFor(unit: string | undefined): "y" | "y1" {
  return axisUnits.value.indexOf(unit) === 1 ? "y1" : "y";
}

type LineDataset = ChartDataset<"line", SeriesPoint[]> & {
  unit?: string;
  threshold?: boolean;
};

function thresholdDataset(
  s: ChartSeries,
  value: number,
  kind: "warn" | "critical",
): LineDataset {
  const color = thresholdColor[kind === "warn" ? "warn" : "critical"]!;
  return {
    label: `${s.label} ${kind === "warn" ? "warning" : "critical"}`,
    data: [
      { x: props.from, y: value },
      { x: props.to, y: value },
    ],
    borderColor: color,
    borderDash: [6, 4],
    borderWidth: 1,
    pointRadius: 0,
    pointHoverRadius: 0,
    fill: false,
    yAxisID: axisFor(s.unit),
    unit: s.unit,
    threshold: true,
  };
}

const data = computed<ChartData<"line", SeriesPoint[]>>(() => {
  const datasets: LineDataset[] = props.series.map((s, i) => ({
    label: s.label,
    data: s.data,
    borderColor: seriesColor(i),
    backgroundColor: fade(seriesColor(i)),
    fill: props.series.length === 1,
    tension: 0.3,
    borderWidth: 2,
    pointRadius: 0,
    pointHoverRadius: 3,
    spanGaps: false,
    yAxisID: axisFor(s.unit),
    unit: s.unit,
  }));
  for (const s of props.series) {
    if (hasThreshold(s.warnAt))
      datasets.push(thresholdDataset(s, s.warnAt, "warn"));
    if (hasThreshold(s.criticalAt))
      datasets.push(thresholdDataset(s, s.criticalAt, "critical"));
  }
  return { datasets };
});

const timeFormat = new Intl.DateTimeFormat(undefined, {
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  hourCycle: "h23",
});

// Keeps an idle byte axis from collapsing into repeated "0 B/s" ticks.
function suggestedMax(unit: string | undefined): { suggestedMax?: number } {
  switch (unitKind(unit)) {
    case "percent":
      return { suggestedMax: 100 };
    case "bytes":
    case "rate":
      return { suggestedMax: 1024 };
    default:
      return {};
  }
}

function axis(unit: string | undefined, position: "left" | "right") {
  const ax = axisStyle(isDark.value);
  return {
    type: "linear" as const,
    position,
    beginAtZero: true,
    ...suggestedMax(unit),
    ticks: {
      color: ax.tick,
      maxTicksLimit: 6,
      callback: (value: number | string) =>
        formatMetricText(Number(value), unit),
    },
    grid: { color: ax.grid, drawOnChartArea: position === "left" },
  };
}

const options = computed<ChartOptions<"line">>(() => {
  const ax = axisStyle(isDark.value);
  const [left, right] = axisUnits.value;
  return {
    responsive: true,
    maintainAspectRatio: false,
    animation: false,
    normalized: true,
    parsing: false,
    interaction: { mode: "nearest", axis: "x", intersect: false },
    plugins: {
      legend: {
        display: props.series.length > 1,
        position: "top",
        labels: {
          color: ax.tick,
          usePointStyle: true,
          boxWidth: 8,
          filter: (item, chartData) =>
            !(chartData.datasets[item.datasetIndex ?? 0] as LineDataset)
              .threshold,
        },
      },
      tooltip: {
        filter: (item) => !(item.dataset as LineDataset).threshold,
        callbacks: {
          title: (items) =>
            items.length
              ? timeFormat.format(new Date(items[0].parsed.x ?? 0))
              : "",
          label: (item) =>
            `${item.dataset.label}: ${formatMetricText(item.parsed.y, (item.dataset as LineDataset).unit)}`,
        },
      },
    },
    scales: {
      x: {
        type: "linear",
        min: props.from,
        max: props.to,
        ticks: {
          color: ax.tick,
          maxTicksLimit: 6,
          maxRotation: 0,
          callback: (value) => timeFormat.format(new Date(Number(value))),
        },
        grid: { display: false },
      },
      y: axis(left, "left"),
      ...(axisUnits.value.length > 1 ? { y1: axis(right, "right") } : {}),
    },
  };
});

const canvasEl = ref<HTMLCanvasElement | null>(null);
const summary = computed(() =>
  props.series
    .map((item) => {
      const latest = item.data[item.data.length - 1]?.y;
      return `${item.label}: ${latest == null ? "no data" : formatMetricText(latest, item.unit)}`;
    })
    .join("; "),
);
useChart(
  canvasEl,
  "line",
  () => data.value as ChartData,
  () => options.value as ChartOptions,
);
</script>

<template>
  <div
    class="rounded-xl border border-surface-200 bg-surface-0 p-4 dark:border-surface-800 dark:bg-surface-900"
  >
    <div class="h-56">
      <canvas ref="canvasEl" role="img" :aria-label="summary">
        {{ summary }}
      </canvas>
    </div>
  </div>
</template>
