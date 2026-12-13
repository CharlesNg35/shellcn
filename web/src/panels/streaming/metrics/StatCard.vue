<script setup lang="ts">
import { computed } from "vue";
import { formatMetric } from "./units";

const props = defineProps<{
  label: string;
  value: number | null;
  unit?: string;
}>();

const display = computed(() => formatMetric(props.value, props.unit));
</script>

<template>
  <div
    class="rounded-xl border border-surface-200 bg-surface-0 p-4 dark:border-surface-800 dark:bg-surface-900"
  >
    <p
      class="text-xs tracking-wide text-surface-500 uppercase dark:text-surface-400"
    >
      {{ label }}
    </p>
    <p class="mt-1 text-2xl font-semibold text-surface-900 dark:text-surface-0">
      <template v-if="display.value === '—'">—</template>
      <template v-else>
        {{ display.value }}
        <span
          v-if="display.unit"
          class="text-base font-normal text-surface-500 dark:text-surface-400"
          >{{ display.unit }}</span
        >
      </template>
    </p>
  </div>
</template>
