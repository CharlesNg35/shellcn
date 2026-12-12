<script setup lang="ts">
import { computed, ref, shallowRef, watch } from "vue";
import { useStream } from "@/composables/useStream";
import { useRenderGate } from "@/composables/panelLifecycle";
import { RingBuffer } from "@/lib/ringBuffer";
import type { StreamFrame } from "@/stores/streamChannels";
import { sampleTimeLabel } from "./metrics/sampleTime";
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
import { opsStatGrid } from "@/primevue/preset";

const props = defineProps<PanelProps>();
const cfg = computed(
  () => (props.config as MetricsPanelConfig | undefined) ?? {},
);

const stats = computed<MetricStat[]>(() => cfg.value.stats ?? []);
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
const historyLimit = computed(() =>
  cfg.value.history && cfg.value.history > 0 ? cfg.value.history : 60,
);

const latest = shallowRef<Record<string, number>>({});
const histories = shallowRef<Record<string, number[]>>({});
const labels = shallowRef<string[]>([]);
const reconnecting = ref(false);
const receivedSample = ref(false);
const availabilityMessage = ref<string | null>(null);

const latestRaw: Record<string, number> = {};
let labelRing = new RingBuffer<string>(historyLimit.value);
let historyRings = new Map<string, RingBuffer<number>>();

watch(historyLimit, (limit) => {
  labelRing = new RingBuffer<string>(limit);
  historyRings = new Map();
});

function historyRing(key: string): RingBuffer<number> {
  let ring = historyRings.get(key);
  if (!ring) {
    ring = new RingBuffer<number>(historyLimit.value);
    historyRings.set(key, ring);
  }
  return ring;
}

const gate = useRenderGate(() => {
  latest.value = { ...latestRaw };
  labels.value = labelRing.toArray();
  const next: Record<string, number[]> = {};
  for (const [key, ring] of historyRings) next[key] = ring.toArray();
  histories.value = next;
});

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
  if (!unavailable && changed) {
    labelRing.push(sampleTimeLabel(frame.ts, meta?.receivedAt));
    for (const s of series.value) {
      if (latestRaw[s.key] == null) continue;
      historyRing(s.key).push(latestRaw[s.key]);
    }
  }
  gate.schedule();
}

const seriesData = computed(() =>
  series.value.map((s) => ({
    label: s.unit ? `${s.label ?? s.key} (${s.unit})` : (s.label ?? s.key),
    data: histories.value[s.key] ?? [],
  })),
);
const latestRow = computed<Row>(() => ({ ...latest.value }));

const { status, error, reconnect } = useStream(
  props.connectionId,
  props.source,
  { resource: props.resource, record: props.record },
  onFrame,
  { replayLimit: historyLimit.value },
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
      <Message v-if="availabilityMessage" severity="warn" :closable="false">{{
        availabilityMessage
      }}</Message>
      <PanelLoader
        v-if="hasMetrics && !receivedSample && !availabilityMessage"
      />
      <div v-if="stats.length && receivedSample" :class="opsStatGrid">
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
          :color-index="i"
        />
      </div>
      <UsageRows
        v-if="usage.length && !availabilityMessage && receivedSample"
        :fields="usage"
        :values="latestRow"
      />
      <SeriesChart
        v-if="series.length && !availabilityMessage && receivedSample"
        :labels="labels"
        :series="seriesData"
      />
      <div
        v-if="!hasMetrics"
        class="flex h-full items-center justify-center text-sm text-surface-400"
      >
        No metrics configured.
      </div>
    </div>
  </div>
</template>
