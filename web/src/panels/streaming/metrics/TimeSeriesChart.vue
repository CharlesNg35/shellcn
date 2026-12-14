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
  thresholdLabelColor,
  unitKind,
} from "./units";
import { formatChartTime } from "./chartTime";
import MetricLegend, { type LegendItem } from "./MetricLegend.vue";
import {
  overlaps,
  placeLabel,
  seriesCrosses,
  thresholdText,
  usageOfLimit,
  type Box,
} from "./thresholdLabels";
import { withGaps, type SeriesWindow } from "./seriesBuffer";

export interface ChartLine {
  key: string;
  label: string;
  color: string;
  warnAt?: number;
  criticalAt?: number;
  // Set when the thresholds are shares of a limit read from the samples.
  limit?: { value: number; warnPct?: number; criticalPct?: number };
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

// Canvas points of every visible series, for keeping labels off the lines.
function visiblePaths(u: uPlot): { xs: number[]; ys: (number | null)[] }[] {
  const xs = Array.from(u.data[0], (x) => u.valToPos(x, "x", true));
  return props.lines.flatMap((l, i) =>
    hidden.value.has(l.key)
      ? []
      : [
          {
            xs,
            ys: Array.from(u.data[i + 1], (y) =>
              y === null || y === undefined ? null : u.valToPos(y, "y", true),
            ),
          },
        ],
  );
}

function drawThresholds(u: uPlot): void {
  const line = thresholdLine();
  if (!line) return;
  const { ctx, bbox } = u;
  const dpr = devicePixelRatio;
  const marks = (
    [
      ["critical", line.criticalAt, line.limit?.criticalPct],
      ["warn", line.warnAt, line.limit?.warnPct],
    ] as const
  ).flatMap(([level, value, percent]) => {
    if (!hasThreshold(value)) return [];
    const y = Math.round(u.valToPos(value, "y", true));
    if (y < bbox.top || y > bbox.top + bbox.height) return [];
    return [{ level, value, percent: line.limit ? percent : undefined, y }];
  });
  if (!marks.length) return;
  ctx.save();
  ctx.lineWidth = dpr;
  ctx.globalAlpha = 0.7;
  ctx.setLineDash([6 * dpr, 4 * dpr]);
  for (const m of marks) {
    ctx.strokeStyle = thresholdColor[m.level]!;
    ctx.beginPath();
    ctx.moveTo(bbox.left, m.y);
    ctx.lineTo(bbox.left + bbox.width, m.y);
    ctx.stroke();
  }
  const owner =
    props.lines.filter((l) => !hidden.value.has(l.key)).length > 1
      ? line.label
      : undefined;
  const paths = visiblePaths(u);
  // A lone series is drawn with its area filled (see `options`).
  const filled = props.lines.length === 1;
  const taken: Box[] = marks.map((m) => ({
    x: bbox.left,
    y: m.y - dpr,
    w: bbox.width,
    h: 2 * dpr,
  }));
  ctx.globalAlpha = 1;
  ctx.font = `${10 * dpr}px ui-sans-serif, system-ui, sans-serif`;
  ctx.textAlign = "left";
  ctx.textBaseline = "top";
  for (const m of marks) {
    const text = thresholdText(m, props.unit, owner);
    const box = placeLabel(
      m.y,
      { w: ctx.measureText(text).width, h: 11 * dpr },
      bbox,
      3 * dpr,
      // Crossing a line is worst, then sitting in a filled area, then
      // touching another threshold's mark.
      (b) => {
        const pad = 3 * dpr;
        if (paths.some((p) => seriesCrosses(p.xs, p.ys, b, { pad }))) return 4;
        const inFill =
          filled &&
          paths.some((p) => seriesCrosses(p.xs, p.ys, b, { pad, filled }));
        return (inFill ? 2 : 0) + (taken.some((t) => overlaps(t, b)) ? 1 : 0);
      },
    );
    taken.push(box);
    ctx.fillStyle =
      thresholdLabelColor[isDark.value ? "dark" : "light"][m.level]!;
    ctx.fillText(text, box.x, box.y);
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
      value: line.limit
        ? usageOfLimit(value, line.limit.value, props.unit)
        : formatMetricText(value, props.unit),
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

// The level a line's latest value has reached, for readers who cannot see
// the threshold marks.
function levelOf(line: ChartLine): "warning" | "critical" | null {
  const value = latest(plotted.value.y[line.key]);
  if (value === null) return null;
  if (hasThreshold(line.criticalAt) && value >= line.criticalAt)
    return "critical";
  if (hasThreshold(line.warnAt) && value >= line.warnAt) return "warning";
  return null;
}

const accessibleName = computed(() => {
  const parts = props.lines.map((line, i) => {
    const item = legendItems.value[i];
    const level = levelOf(line);
    const named =
      props.lines.length === 1 && line.label === props.title
        ? item.value
        : `${item.label}: ${item.value}`;
    return level ? `${named}, past the ${level} threshold` : named;
  });
  return `${props.title}. ${parts.join("; ")}`;
});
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
        :aria-label="accessibleName"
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
