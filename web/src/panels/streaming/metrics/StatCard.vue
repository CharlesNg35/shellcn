<script setup lang="ts">
import { computed } from "vue";
import { opsStaleValue, opsStatTile } from "@/primevue/preset";
import StaleCaption from "../../shared/StaleCaption.vue";
import { cn } from "@/utils/cn";
import { formatMetric } from "./units";

const props = defineProps<{
  label: string;
  value: number | null;
  unit?: string;
  stale?: boolean;
  staleCaption?: string;
}>();

const display = computed(() => formatMetric(props.value, props.unit));
const gap = computed(() =>
  display.value.unit && display.value.unit !== "%" ? "\u00a0" : "",
);
</script>

<template>
  <div :class="cn(opsStatTile, 'flex min-w-0 flex-col gap-1 px-4 py-3')">
    <p
      class="truncate text-xs font-medium tracking-wide text-muted-color uppercase"
      :title="label"
    >
      {{ label }}
    </p>
    <p
      :class="
        cn(
          'truncate text-2xl font-semibold text-surface-900 tabular-nums dark:text-surface-0',
          stale && opsStaleValue,
        )
      "
      :data-stale="stale || undefined"
    >
      <template v-if="display.value === '—'">—</template>
      <template v-else
        >{{ display.value }}{{ gap
        }}<span
          v-if="display.unit"
          class="text-base font-normal text-muted-color"
          >{{ display.unit }}</span
        >
      </template>
    </p>
    <StaleCaption v-if="stale" :caption="staleCaption" />
  </div>
</template>
