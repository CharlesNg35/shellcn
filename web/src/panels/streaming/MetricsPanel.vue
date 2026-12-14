<script setup lang="ts">
import { computed, ref, shallowRef, watch } from "vue";
import Message from "primevue/message";
import { useStream } from "@/composables/useStream";
import { onConnectionRecovered } from "@/composables/useConnectionPresence";
import { useStaleWhileOffline } from "@/composables/useStaleWhileOffline";
import { useRenderGate } from "@/composables/panelLifecycle";
import type { StreamFrame } from "@/stores/streamChannels";
import { sampleTime } from "./metrics/sampleTime";
import {
  SeriesBuffer,
  type SeriesSample,
  type SeriesWindow,
} from "./metrics/seriesBuffer";
import { chartGroups } from "./metrics/chartGroups";
import { chartSpan } from "./metrics/chartSpan";
import { formatDurationSeconds } from "@/lib/format";
import type { PanelProps } from "../core/types";
import type {
  MetricGauge,
  MetricStat,
  MetricUsage,
  MetricsPanelConfig,
  Row,
} from "@/types/projection";
import StreamStatusBar from "./StreamStatusBar.vue";
import PanelLoader from "@/components/PanelLoader.vue";
import StatCard from "./metrics/StatCard.vue";
import GaugeChart from "./metrics/GaugeChart.vue";
import TimeSeriesChart from "./metrics/TimeSeriesChart.vue";
import MetricsRangePicker from "./metrics/MetricsRangePicker.vue";
import { rangeLabel, useMetricsView } from "./metrics/metricsRange";
import UsageRows from "./metrics/UsageRows.vue";
import { opsStatGrid } from "@/primevue/preset";
import { useBalancedGrid } from "@/composables/useBalancedGrid";

const props = defineProps<PanelProps>();
const cfg = computed(
  () => (props.config as MetricsPanelConfig | undefined) ?? {},
);

const stats = computed<MetricStat[]>(() => cfg.value.stats ?? []);
const statGrid = ref<HTMLElement | null>(null);
const statColumns = useBalancedGrid(statGrid, () => stats.value.length);
const gauges = computed<MetricGauge[]>(() => cfg.value.gauges ?? []);
const usage = computed<MetricUsage[]>(() => cfg.value.usage ?? []);
const usageMetricKeys = computed(() => {
  const keys = new Set<string>();
  for (const field of usage.value) {
    keys.add(field.key);
    if (field.usage?.percentKey) keys.add(field.usage.percentKey);
    if (field.usage?.usedKey) keys.add(field.usage.usedKey);
  }
  return keys;
});
const visibleGauges = computed<MetricGauge[]>(() =>
  gauges.value.filter((gauge) => !usageMetricKeys.value.has(gauge.key)),
);
const series = computed(() => cfg.value.series ?? []);
const hasMetrics = computed(
  () =>
    stats.value.length +
      visibleGauges.value.length +
      usage.value.length +
      series.value.length >
    0,
);

const RETENTION_MS = 3_600_000;
const { range, syncKey, shared } = useMetricsView();

const latest = shallowRef<Record<string, number>>({});
// Thresholds relative to a sample field follow that field, read through a
// string so the charts rebuild only when a base value actually changes.
const thresholdBases = computed(() => {
  const keys = [
    ...new Set(
      series.value.flatMap((s) => (s.thresholdOf ? [s.thresholdOf] : [])),
    ),
  ];
  return JSON.stringify(keys.map((k) => [k, latest.value[k] ?? null]));
});
const groups = computed(() => {
  const bases = new Map<string, number | null>(
    JSON.parse(thresholdBases.value),
  );
  return chartGroups(series.value, (k) => bases.get(k) ?? undefined);
});
const chartData = shallowRef<SeriesWindow>({ x: [], y: {} });
const windowEnd = ref(Date.now());
const span = shallowRef(chartSpan(undefined, Date.now(), range.value));
const reconnecting = ref(false);
const receivedSample = ref(false);
const availabilityMessage = ref<string | null>(null);
// A partial sample charts what it has and names what is missing.
const partialMessage = ref<string | null>(null);

const latestRaw: Record<string, number> = {};
const staleness = useStaleWhileOffline(() => props.connectionId);
const stale = staleness.stale;
const staleCaption = staleness.caption;
let liveSeen = false;
let buffer = new SeriesBuffer(
  series.value.map((s) => s.key),
  { retentionMs: RETENTION_MS },
);
watch(series, (next) => {
  buffer = new SeriesBuffer(
    next.map((s) => s.key),
    { retentionMs: RETENTION_MS },
  );
});

const gate = useRenderGate(() => {
  latest.value = { ...latestRaw };
  const end = buffer.latest ?? Date.now();
  windowEnd.value = end;
  chartData.value = buffer.window(end - range.value);
  span.value = chartSpan(chartData.value.x[0], end, range.value);
});
watch(range, () => gate.schedule());

function keepLatest(frame: Record<string, unknown>): boolean {
  let changed = false;
  for (const [k, v] of Object.entries(frame)) {
    if (typeof v === "number" && k !== "ts") {
      latestRaw[k] = v;
      changed = true;
    }
  }
  return changed;
}

function isUnavailable(frame: Record<string, unknown>): boolean {
  return frame.metricsAvailable === false || frame.available === false;
}

function onBackfill(frames: unknown[]): void {
  const samples: SeriesSample[] = [];
  let newest: Record<string, unknown> | null = null;
  let newestTs = -Infinity;
  for (const f of frames) {
    if (!f || typeof f !== "object") continue;
    const frame = f as Record<string, unknown>;
    const ts = sampleTime(frame.ts).getTime();
    if (isUnavailable(frame)) samples.push({ ts, values: {} });
    else if (series.value.some((s) => typeof frame[s.key] === "number"))
      samples.push({ ts, values: frame });
    if (ts > newestTs && !isUnavailable(frame)) {
      newest = frame;
      newestTs = ts;
    }
  }
  buffer.merge(samples);
  // Until a live frame arrives, the newest past sample is the current value.
  if (newest && !liveSeen && keepLatest(newest)) {
    receivedSample.value = true;
    staleness.markSeen(newestTs);
  }
  gate.schedule();
}

function onFrame(raw: string, meta?: StreamFrame): void {
  let frame: Record<string, unknown>;
  try {
    frame = JSON.parse(raw);
  } catch {
    return;
  }
  if (Array.isArray(frame.backfill)) {
    onBackfill(frame.backfill);
    return;
  }
  const unavailable = isUnavailable(frame);
  // Keep any context the backend still sent (e.g. requests/limits) visible; only the
  // live-usage charts are hidden when the source is unavailable.
  availabilityMessage.value = unavailable
    ? typeof frame.message === "string"
      ? frame.message
      : "Live metrics are unavailable."
    : null;
  partialMessage.value =
    !unavailable && frame.metricsPartial === true
      ? typeof frame.message === "string"
        ? frame.message
        : "Some metrics could not be read."
      : null;
  liveSeen = true;
  const ts = sampleTime(frame.ts, meta?.receivedAt).getTime();
  if (keepLatest(frame)) {
    receivedSample.value = true;
    if (!unavailable) staleness.markSeen(ts);
  }
  // An unavailable sample still advances time, as a gap in every series; a
  // sample carrying none of the charted series (a source's first frame, before
  // it has a rate) adds nothing.
  if (unavailable) buffer.push(ts, {});
  else if (series.value.some((s) => typeof frame[s.key] === "number"))
    buffer.push(ts, frame);
  gate.schedule();
}

const latestRow = computed<Row>(() => ({ ...latest.value }));
// An unavailable source hides current-value cells, unless its agent is offline:
// then the last values stay, marked stale, so the overview still says something.
const showCurrent = computed(
  () => receivedSample.value && (!availabilityMessage.value || stale.value),
);
const windowStart = computed(() => span.value.from);
const collectedText = computed(() => {
  const first = chartData.value.x[0] ?? windowEnd.value;
  const have = formatDurationSeconds((windowEnd.value - first) / 1000);
  return `Collecting… ${have} of ${rangeLabel(range.value)}`;
});
const showCharts = computed(
  () =>
    series.value.length > 0 &&
    (receivedSample.value || chartData.value.x.length > 0),
);

const { status, error, reconnect } = useStream(
  props.connectionId,
  props.source,
  { resource: props.resource, record: props.record },
  onFrame,
  { replayLimit: 3600 },
);

// Once the stream itself has dropped, the status bar says why; the last
// sample's "unavailable" note would only repeat it.
const sampleNote = computed(() =>
  status.value === "open"
    ? (availabilityMessage.value ?? partialMessage.value)
    : null,
);

async function onReconnect(): Promise<void> {
  reconnecting.value = true;
  try {
    await reconnect();
  } finally {
    reconnecting.value = false;
  }
}

// The server backs off between failed samples; once the agent is back, reopen
// rather than keep showing its outage until the next attempt.
onConnectionRecovered(
  () => props.connectionId,
  () => {
    if (availabilityMessage.value) void onReconnect();
  },
);

defineExpose({ onFrame });
</script>

<template>
  <div class="flex h-full flex-col">
    <StreamStatusBar
      :status="status"
      :error="error"
      :reconnecting="reconnecting"
      can-reconnect
      @reconnect="onReconnect"
    />
    <div class="@container min-h-0 flex-1 space-y-3 overflow-auto p-3">
      <Message v-if="sampleNote" severity="warn" :closable="false">{{
        sampleNote
      }}</Message>
      <PanelLoader
        v-if="
          hasMetrics && !receivedSample && !showCharts && !availabilityMessage
        "
      />
      <div
        v-if="stats.length && receivedSample"
        ref="statGrid"
        :class="opsStatGrid"
        :style="statColumns"
      >
        <StatCard
          v-for="s in stats"
          :key="s.key"
          :label="s.label ?? s.key"
          :value="latest[s.key] ?? null"
          :unit="s.unit"
          :stale="stale"
          :stale-caption="staleCaption"
        />
      </div>
      <div
        v-if="visibleGauges.length && showCurrent"
        class="grid grid-cols-[repeat(auto-fit,minmax(10rem,1fr))] gap-3"
      >
        <GaugeChart
          v-for="(g, i) in visibleGauges"
          :key="g.key"
          :label="g.label ?? g.key"
          :value="latest[g.key] ?? null"
          :max="g.max ?? 100"
          :unit="g.unit"
          :warn-at="g.warnAt"
          :critical-at="g.criticalAt"
          :lower-is-worse="g.lowerIsWorse"
          :color-index="i"
          :stale="stale"
          :stale-caption="staleCaption"
        />
      </div>
      <UsageRows
        v-if="usage.length && showCurrent"
        :fields="usage"
        :values="latestRow"
        :stale="stale"
        :stale-caption="staleCaption"
      />
      <section v-if="showCharts" class="space-y-2" aria-label="Metric history">
        <div
          v-if="!shared || span.collecting"
          class="flex min-h-7 items-center justify-between gap-2"
        >
          <h3
            v-if="!shared"
            class="text-xs font-medium tracking-wide text-surface-500 uppercase dark:text-surface-400"
          >
            History
          </h3>
          <span
            v-if="span.collecting"
            class="mr-auto text-xs text-muted-color"
            role="status"
            data-test="metrics-collecting"
            >{{ collectedText }}</span
          >
          <MetricsRangePicker v-if="!shared" v-model="range" />
        </div>
        <div
          class="grid grid-cols-1 gap-3 @3xl:grid-cols-[repeat(auto-fit,minmax(24rem,1fr))]"
        >
          <TimeSeriesChart
            v-for="g in groups"
            :key="g.key"
            :title="g.title"
            :unit="g.unit"
            :lines="g.lines"
            :data="chartData"
            :from="windowStart"
            :to="windowEnd"
            :sync-key="syncKey"
            :hide-title="shared && groups.length === 1"
            :stale="stale"
            :stale-caption="staleCaption"
          />
        </div>
      </section>
      <div
        v-if="!hasMetrics"
        class="flex h-full items-center justify-center text-sm text-muted-color"
      >
        No metrics configured.
      </div>
    </div>
  </div>
</template>
