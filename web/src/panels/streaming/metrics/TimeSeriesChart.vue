<script setup lang="ts">
import { computed, ref } from "vue";
import type uPlot from "uplot";
import { useTheme } from "@/composables/useTheme";
import { axisStyle, fade } from "./chartTheme";
import { useUPlot } from "./useUPlot";
import {
  formatMetricText,
  hasThreshold,
  thresholdColor,
  unitKind,
} from "./units";
import { formatChartTime } from "./chartTime";
import MetricLegend, { type LegendItem } from "./MetricLegend.vue";
import { withGaps, type SeriesWindow } from "./seriesBuffer";

export interface ChartLine {
  key: string;
  label: string;
  color: string;
  warnAt?: number;
  criticalAt?: number;
}

const props = defineProps<{
  title: string;
  unit?: string;
  lines: ChartLine[];
  data: SeriesWindow;
  // The visible window in unix milliseconds.
  from: number;
  to: number;
  syncKey: string;
  // The surrounding card already names the chart.
  hideTitle?: boolean;
  // The source went away: the last readout is kept but marked as old.
  stale?: boolean;
  staleCaption?: string;
}>();

const HEIGHT = 168;
const { isDark } = useTheme();
const hidden = ref<Set<string>>(new Set());
const cursorIdx = ref<number | null>(null);
const host = ref<HTMLElement | null>(null);

const hasPoints = computed(() =>
  props.lines.some((l) => props.data.y[l.key]?.some((v) => v !== null)),
);

function yRange(_u: uPlot, min: number | null, max: number | null) {
  const hi = max ?? 0;
  const lo = Math.min(0, min ?? 0);
  switch (unitKind(props.unit)) {
    case "percent":
      return [lo, Math.max(100, hi)] as uPlot.Range.MinMax;
    case "bytes":
    case "rate":
      return [lo, Math.max(1024, hi * 1.1)] as uPlot.Range.MinMax;
    default:
      return [lo, hi > 0 ? hi * 1.1 : 1] as uPlot.Range.MinMax;
  }
}

// Threshold lines are drawn only while one visible line declares them, so a
// chart never shows lines nobody can tell apart.
function thresholdLine(): ChartLine | null {
  const declaring = props.lines.filter(
    (l) =>
      !hidden.value.has(l.key) &&
      (hasThreshold(l.warnAt) || hasThreshold(l.criticalAt)),
  );
  return declaring.length === 1 ? declaring[0] : null;
}

function drawThresholds(u: uPlot): void {
  const line = thresholdLine();
  if (!line) return;
  const { ctx, bbox } = u;
  ctx.save();
  ctx.lineWidth = devicePixelRatio;
  ctx.globalAlpha = 0.7;
  ctx.setLineDash([6 * devicePixelRatio, 4 * devicePixelRatio]);
  for (const [value, level] of [
    [line.warnAt, "warn"],
    [line.criticalAt, "critical"],
  ] as const) {
    if (!hasThreshold(value)) continue;
    const y = Math.round(u.valToPos(value, "y", true));
    if (y < bbox.top || y > bbox.top + bbox.height) continue;
    ctx.strokeStyle = thresholdColor[level]!;
    ctx.beginPath();
    ctx.moveTo(bbox.left, y);
    ctx.lineTo(bbox.left + bbox.width, y);
    ctx.stroke();
    // Name whose threshold it is, so a shared chart never reads it as another
    // line's.
    ctx.fillStyle = thresholdColor[level]!;
    ctx.font = `${10 * devicePixelRatio}px ui-sans-serif, system-ui, sans-serif`;
    ctx.textAlign = "right";
    ctx.textBaseline = "bottom";
    ctx.fillText(
      `${line.label} ${formatMetricText(value, props.unit)}`,
      bbox.left + bbox.width - 4 * devicePixelRatio,
      y - 2 * devicePixelRatio,
    );
  }
  ctx.restore();
}

const SPARSE_POINTS = 6;

function sparse(u: uPlot, seriesIdx: number, idx0: number, idx1: number) {
  const values = u.data[seriesIdx];
  let count = 0;
  for (let i = idx0; i <= idx1; i++) {
    if (values[i] !== null && values[i] !== undefined) {
      count += 1;
      if (count >= SPARSE_POINTS) return false;
    }
  }
  return true;
}

// Byte axes step in powers of two so ticks read 256 B, 512 B, 1 KiB.
const BINARY_INCRS = Array.from({ length: 60 }, (_, k) => 2 ** k);

const options = computed<Omit<uPlot.Options, "width" | "height">>(() => {
  const ax = axisStyle(isDark.value);
  const axis = {
    stroke: ax.tick,
    grid: { stroke: ax.grid, width: 1 },
    ticks: { show: false },
    font: "11px ui-sans-serif, system-ui, sans-serif",
  };
  const single = props.lines.length === 1;
  return {
    ms: 1,
    legend: { show: false },
    cursor: {
      sync: { key: props.syncKey, setSeries: false },
      drag: { x: false, y: false, setScale: false },
      points: { size: 7, width: 2 },
    },
    scales: {
      x: { time: true, range: () => [props.from, props.to] },
      y: { range: yRange },
    },
    axes: [
      {
        ...axis,
        space: 64,
        values: (_u, splits) => splits.map((v) => formatChartTime(v)),
      },
      {
        ...axis,
        size: 72,
        incrs: ["bytes", "rate"].includes(unitKind(props.unit))
          ? BINARY_INCRS
          : undefined,
        values: (_u, splits) =>
          splits.map((v) => formatMetricText(v, props.unit)),
      },
    ],
    series: [
      {},
      ...props.lines.map((line) => ({
        label: line.label,
        stroke: line.color,
        width: 1.5,
        fill: single ? fade(line.color, 0.12) : undefined,
        spanGaps: false,
        show: !hidden.value.has(line.key),
        // Dots while a line has only a few samples, so a fresh source reads
        // as points that grow into a line rather than an unlabeled dash.
        points: { show: sparse, size: 5, width: 1 },
      })),
    ],
    hooks: {
      setCursor: [
        (u: uPlot) => {
          cursorIdx.value = u.cursor.idx ?? null;
        },
      ],
      draw: [drawThresholds],
    },
  };
});

// A stretch with no samples (nobody watched, the source was down) breaks the
// line instead of being bridged by a straight segment.
const plotted = computed(() => withGaps(props.data));
const aligned = computed<uPlot.AlignedData>(() => [
  plotted.value.x,
  ...props.lines.map((l) => plotted.value.y[l.key] ?? []),
]);

useUPlot(
  host,
  () => options.value,
  () => aligned.value,
  () => HEIGHT,
);

function latest(values: (number | null)[] | undefined): number | null {
  if (!values) return null;
  for (let i = values.length - 1; i >= 0; i--) {
    if (values[i] !== null) return values[i];
  }
  return null;
}

const hovering = computed(
  () => cursorIdx.value !== null && cursorIdx.value < plotted.value.x.length,
);

const legendItems = computed<LegendItem[]>(() => {
  const idx = cursorIdx.value;
  return props.lines.map((line) => {
    const values = plotted.value.y[line.key];
    const value =
      hovering.value && idx !== null ? (values?.[idx] ?? null) : latest(values);
    return {
      key: line.key,
      label: line.label,
      color: line.color,
      value: formatMetricText(value, props.unit),
      hidden: hidden.value.has(line.key),
    };
  });
});

const readoutTime = computed(() =>
  hovering.value && cursorIdx.value !== null
    ? formatChartTime(plotted.value.x[cursorIdx.value], true)
    : props.stale
      ? (props.staleCaption ?? "Latest")
      : "Latest",
);

function toggle(key: string): void {
  const next = new Set(hidden.value);
  if (next.has(key)) next.delete(key);
  else next.add(key);
  if (next.size === props.lines.length) return;
  hidden.value = next;
}

const summary = computed(() =>
  legendItems.value.map((i) => `${i.label}: ${i.value}`).join("; "),
);
</script>

<template>
  <figure
    class="m-0 flex min-w-0 flex-col gap-1.5 rounded-lg border border-surface-200/70 px-3 pt-2.5 pb-1 dark:border-surface-800/70"
    data-test="metrics-chart"
    :data-points="data.x.length"
  >
    <figcaption class="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
      <span
        v-if="!hideTitle"
        class="text-xs font-semibold tracking-wide text-surface-600 uppercase dark:text-surface-300"
        >{{ title }}</span
      >
      <span
        class="ml-auto text-xs text-muted-color tabular-nums"
        aria-live="off"
        >{{ readoutTime }}</span
      >
    </figcaption>
    <MetricLegend
      :items="legendItems"
      :stale="stale && !hovering"
      :data-stale="(stale && !hovering) || undefined"
      @toggle="toggle"
    />
    <div class="relative" :style="{ height: `${HEIGHT}px` }">
      <div
        ref="host"
        class="h-full w-full"
        role="img"
        :aria-label="`${title}. ${summary}`"
      />
      <div
        v-if="!hasPoints"
        class="pointer-events-none absolute inset-0 flex items-center justify-center"
        data-test="metrics-chart-waiting"
      >
        <span
          class="rounded-md bg-surface-0/90 px-2 py-1 text-xs text-muted-color dark:bg-surface-900/90"
          >Waiting for samples…</span
        >
      </div>
    </div>
  </figure>
</template>
