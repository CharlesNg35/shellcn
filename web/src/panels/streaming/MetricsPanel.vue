<script setup lang="ts">
import { computed, ref, shallowRef, watch } from "vue";
import { useLocalStorage } from "@vueuse/core";
import SelectButton from "primevue/selectbutton";
import { useStream } from "@/composables/useStream";
import { useRenderGate } from "@/composables/panelLifecycle";
import type { StreamFrame } from "@/stores/streamChannels";
import { sampleTime } from "./metrics/sampleTime";
import { SeriesBuffer, type ChartSeries } from "./metrics/seriesBuffer";
import type { PanelProps } from "../core/types";
import type {
  MetricGauge,
  MetricSeries,
  MetricStat,
  MetricUsage,
  MetricsPanelConfig,
  Row,
} from "@/types/projection";
import StreamStatusBar from "./StreamStatusBar.vue";
import PanelLoader from "@/components/PanelLoader.vue";
import Message from "primevue/message";
import StatCard from "./metrics/StatCard.vue";
import GaugeChart from "./metrics/GaugeChart.vue";
import SeriesChart from "./metrics/SeriesChart.vue";
import UsageRows from "./metrics/UsageRows.vue";
import { opsStatGrid, segmentTextOption } from "@/primevue/preset";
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
const series = computed<MetricSeries[]>(() => cfg.value.series ?? []);
const hasMetrics = computed(
  () =>
    stats.value.length +
      visibleGauges.value.length +
      usage.value.length +
      series.value.length >
    0,
);
const RANGES = [
  { label: "1m", value: 60_000, title: "Last minute" },
  { label: "5m", value: 300_000, title: "Last 5 minutes" },
  { label: "15m", value: 900_000, title: "Last 15 minutes" },
  { label: "1h", value: 3_600_000, title: "Last hour" },
];
// Enough points for the widest range at one sample a second.
const SERIES_CAPACITY = 3600;
const range = useLocalStorage("shellcn.metrics.range", 300_000);

const latest = shallowRef<Record<string, number>>({});
const chartSeries = shallowRef<ChartSeries[]>([]);
const windowEnd = ref(Date.now());
const reconnecting = ref(false);
const receivedSample = ref(false);
const availabilityMessage = ref<string | null>(null);

const latestRaw: Record<string, number> = {};
let buffer = new SeriesBuffer(
  series.value.map((s) => s.key),
  SERIES_CAPACITY,
);
watch(series, (next) => {
  buffer = new SeriesBuffer(
    next.map((s) => s.key),
    SERIES_CAPACITY,
  );
});

function publishSeries(): void {
  const end = buffer.latest ?? Date.now();
  windowEnd.value = end;
  const from = end - range.value;
  chartSeries.value = series.value.map((s) => ({
    label: s.label ?? s.key,
    unit: s.unit,
    warnAt: s.warnAt,
    criticalAt: s.criticalAt,
    data: buffer.window(s.key, from),
  }));
}

const gate = useRenderGate(() => {
  latest.value = { ...latestRaw };
  publishSeries();
});
watch(range, () => gate.schedule());

function onFrame(raw: string, meta?: StreamFrame): void {
  let frame: Record<string, unknown>;
  try {
    frame = JSON.parse(raw);
  } catch {
    return;
  }
  const unavailable =
    frame.metricsAvailable === false || frame.available === false;
  let changed = false;
  for (const [k, v] of Object.entries(frame)) {
    if (typeof v === "number" && k !== "ts") {
      latestRaw[k] = v;
      changed = true;
    }
  }
  // Keep any context the backend still sent (e.g. requests/limits) visible; only the
  // live-usage charts are hidden when the source is unavailable.
  availabilityMessage.value = unavailable
    ? typeof frame.message === "string"
      ? frame.message
      : "Live metrics are unavailable."
    : null;
  if (changed) receivedSample.value = true;
  const ts = sampleTime(frame.ts, meta?.receivedAt).getTime();
  // An unavailable sample still advances time, as a gap in every series.
  buffer.push(ts, unavailable ? {} : frame);
  gate.schedule();
}

const latestRow = computed<Row>(() => ({ ...latest.value }));
const windowStart = computed(() => windowEnd.value - range.value);

const { status, error, reconnect } = useStream(
  props.connectionId,
  props.source,
  { resource: props.resource, record: props.record },
  onFrame,
  { replayLimit: SERIES_CAPACITY },
);

// Once the stream itself has dropped, the status bar says why; the last
// sample's "unavailable" note would only repeat it.
const sampleNote = computed(() =>
  status.value === "open" ? availabilityMessage.value : null,
);

async function onReconnect(): Promise<void> {
  reconnecting.value = true;
  try {
    await reconnect();
  } finally {
    reconnecting.value = false;
  }
}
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
    <div class="min-h-0 flex-1 space-y-4 overflow-auto p-4">
      <Message v-if="sampleNote" severity="warn" :closable="false">{{
        sampleNote
      }}</Message>
      <PanelLoader
        v-if="hasMetrics && !receivedSample && !availabilityMessage"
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
        />
      </div>
      <div
        v-if="visibleGauges.length && !availabilityMessage && receivedSample"
        class="grid grid-cols-[repeat(auto-fit,minmax(12rem,1fr))] gap-3"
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
        />
      </div>
      <UsageRows
        v-if="usage.length && !availabilityMessage && receivedSample"
        :fields="usage"
        :values="latestRow"
      />
      <section
        v-if="series.length && receivedSample"
        class="space-y-2"
        aria-label="Metric history"
      >
        <div class="flex items-center justify-between gap-2">
          <h3
            class="text-xs font-medium tracking-wide text-surface-500 uppercase dark:text-surface-400"
          >
            History
          </h3>
          <SelectButton
            v-model="range"
            :options="RANGES"
            option-label="label"
            option-value="value"
            :allow-empty="false"
            aria-label="Time range"
            data-test="metrics-range"
            :pt="{
              pcToggleButton: {
                root: { class: segmentTextOption() },
              },
            }"
          >
            <template #option="{ option }">
              <span :title="option.title">{{ option.label }}</span>
            </template>
          </SelectButton>
        </div>
        <SeriesChart
          :series="chartSeries"
          :from="windowStart"
          :to="windowEnd"
        />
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
