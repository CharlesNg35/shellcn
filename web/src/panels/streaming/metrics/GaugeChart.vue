<script setup lang="ts">
import { computed, ref } from "vue";
import { usePreferredReducedMotion } from "@vueuse/core";
import type { ChartData, ChartOptions } from "chart.js";
import { useTheme } from "@/composables/useTheme";
import { seriesColor } from "./chartTheme";
import { useChart } from "./useChart";
import {
  formatMetric,
  hasThreshold,
  healthyColor,
  thresholdColor,
  thresholdLevel,
} from "./units";

const props = withDefaults(
  defineProps<{
    label: string;
    value: number | null;
    max?: number;
    unit?: string;
    colorIndex?: number;
    warnAt?: number;
    criticalAt?: number;
    lowerIsWorse?: boolean;
  }>(),
  {
    max: 100,
    unit: "",
    colorIndex: 0,
    warnAt: undefined,
    criticalAt: undefined,
    lowerIsWorse: false,
  },
);

const { isDark } = useTheme();
const reducedMotion = usePreferredReducedMotion();
const animationDuration = computed(() =>
  reducedMotion.value === "reduce" ? 0 : 400,
);
const level = computed(() =>
  thresholdLevel(
    props.value,
    props.warnAt,
    props.criticalAt,
    props.lowerIsWorse,
  ),
);
const color = computed(
  () =>
    thresholdColor[level.value] ??
    (hasThreshold(props.warnAt) || hasThreshold(props.criticalAt)
      ? healthyColor
      : seriesColor(props.colorIndex)),
);

const pct = computed(() => {
  if (props.value === null) return 0;
  const max = props.max && props.max > 0 ? props.max : 100;
  return Math.max(0, Math.min(100, (props.value / max) * 100));
});

const data = computed<ChartData>(() => ({
  labels: ["value", "rest"],
  datasets: [
    {
      data: [pct.value, 100 - pct.value],
      backgroundColor: [
        color.value,
        isDark.value ? "rgba(255,255,255,0.08)" : "rgba(0,0,0,0.06)",
      ],
      borderWidth: 0,
    },
  ],
}));

const options = computed<ChartOptions>(() => ({
  cutout: "78%",
  responsive: true,
  maintainAspectRatio: false,
  plugins: { legend: { display: false }, tooltip: { enabled: false } },
  animation: { duration: animationDuration.value },
}));

const canvasEl = ref<HTMLCanvasElement | null>(null);
useChart(
  canvasEl,
  "doughnut",
  () => data.value,
  () => options.value,
);

const display = computed(() => {
  if (props.value === null) return { value: "—", unit: "" };
  if (props.unit && props.unit !== "%") {
    return formatMetric(props.value, props.unit);
  }
  return { value: String(Math.round(pct.value)), unit: "%" };
});
</script>

<template>
  <div
    class="flex flex-col items-center rounded-xl border border-surface-200 bg-surface-0 p-4 dark:border-surface-800 dark:bg-surface-900"
  >
    <div class="relative h-28 w-28">
      <canvas
        ref="canvasEl"
        role="img"
        :aria-label="`${label}: ${display.value}${display.unit}`"
      >
        {{ label }}: {{ display.value }}{{ display.unit }}
      </canvas>
      <div class="absolute inset-0 flex flex-col items-center justify-center">
        <span
          class="text-xl font-semibold text-surface-900 dark:text-surface-0"
          >{{ display.value }}</span
        >
        <span class="text-xs text-muted-color">{{ display.unit }}</span>
      </div>
    </div>
    <p class="mt-2 text-sm font-medium text-surface-600 dark:text-surface-300">
      {{ label }}
    </p>
    <p
      v-if="level !== 'ok'"
      class="mt-0.5 text-xs font-medium"
      :class="
        level === 'critical'
          ? 'text-red-600 dark:text-red-400'
          : 'text-amber-600 dark:text-amber-400'
      "
      data-test="gauge-level"
    >
      {{ level === "critical" ? "Critical" : lowerIsWorse ? "Low" : "High" }}
    </p>
  </div>
</template>
