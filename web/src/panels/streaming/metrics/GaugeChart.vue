<script setup lang="ts">
import { computed } from "vue";
import Knob from "primevue/knob";
import { useTheme } from "@/composables/useTheme";
import { opsStaleValue } from "@/primevue/preset";
import StaleCaption from "../../shared/StaleCaption.vue";
import { seriesColor } from "./chartTheme";
import {
  formatMetric,
  hasThreshold,
  healthyColor,
  lightHealthyColor,
  lightThresholdColor,
  thresholdColor,
  thresholdLabel,
  thresholdLevel,
  thresholdTextClass,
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
    stale?: boolean;
    staleCaption?: string;
  }>(),
  {
    max: 100,
    unit: "",
    colorIndex: 0,
    warnAt: undefined,
    criticalAt: undefined,
    lowerIsWorse: false,
    stale: false,
    staleCaption: undefined,
  },
);

const level = computed(() =>
  thresholdLevel(
    props.value,
    props.warnAt,
    props.criticalAt,
    props.lowerIsWorse,
  ),
);
const { isDark } = useTheme();
const color = computed(
  () =>
    (isDark.value ? thresholdColor : lightThresholdColor)[level.value] ??
    (hasThreshold(props.warnAt) || hasThreshold(props.criticalAt)
      ? isDark.value
        ? healthyColor
        : lightHealthyColor
      : seriesColor(props.colorIndex)),
);

const pct = computed(() => {
  if (props.value === null) return 0;
  const max = props.max && props.max > 0 ? props.max : 100;
  return Math.max(0, Math.min(100, (props.value / max) * 100));
});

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
    class="flex flex-col items-center rounded-lg border border-surface-200 bg-surface-0 p-3 dark:border-surface-800 dark:bg-surface-900"
  >
    <div
      class="relative h-28 w-28"
      :class="stale && opsStaleValue"
      :data-stale="stale || undefined"
    >
      <Knob
        :model-value="Math.round(pct)"
        readonly
        :size="112"
        :stroke-width="10"
        :show-value="false"
        :value-color="color"
        :aria-label="`${label}: ${display.value}${display.unit}`"
      />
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
      :class="thresholdTextClass[level]"
      data-test="gauge-level"
    >
      {{ thresholdLabel(level, lowerIsWorse) }}
    </p>
    <StaleCaption v-if="stale" class="mt-0.5" :caption="staleCaption" />
  </div>
</template>
