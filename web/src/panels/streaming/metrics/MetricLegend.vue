<script setup lang="ts">
import Button from "primevue/button";
import { opsStaleValue } from "@/primevue/preset";

export interface LegendItem {
  key: string;
  label: string;
  color: string;
  value: string;
  hidden: boolean;
}

defineProps<{ items: LegendItem[]; stale?: boolean }>();
const emit = defineEmits<{ toggle: [key: string] }>();
</script>

<template>
  <ul class="m-0 flex list-none flex-wrap gap-x-1 gap-y-0.5 p-0">
    <li v-for="item in items" :key="item.key">
      <Button
        text
        size="small"
        :aria-pressed="!item.hidden"
        :title="item.hidden ? `Show ${item.label}` : `Hide ${item.label}`"
        :class="[
          'gap-2 px-1.5 py-0.5 text-xs',
          item.hidden ? 'opacity-50' : '',
        ]"
        data-test="metrics-legend-item"
        @click="emit('toggle', item.key)"
      >
        <span
          aria-hidden="true"
          class="h-0.5 w-3 shrink-0 rounded-full"
          :style="{ backgroundColor: item.color }"
        />
        <span
          :class="[
            'text-surface-600 dark:text-surface-300',
            item.hidden ? 'line-through' : '',
          ]"
          >{{ item.label }}</span
        >
        <span
          :class="[
            'min-w-[4.5rem] text-left font-semibold text-surface-900 tabular-nums dark:text-surface-0',
            stale && opsStaleValue,
          ]"
          >{{ item.value }}</span
        >
      </Button>
    </li>
  </ul>
</template>
