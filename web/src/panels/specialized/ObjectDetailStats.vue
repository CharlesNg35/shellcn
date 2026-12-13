<script setup lang="ts">
import ProgressBar from "primevue/progressbar";
import type { ObjectDetailField, Row } from "@/types/projection";
import BoolValue from "../shared/BoolValue.vue";
import StatusBadge from "../shared/StatusBadge.vue";
import { opsStatGrid } from "@/primevue/preset";
import {
  boolValue,
  formatFieldValue,
  humanize,
  usageCaption,
  usagePercent,
  usageToneClass,
  valueFor,
} from "./objectDetailFormat";

const props = defineProps<{ fields: ObjectDetailField[]; record: Row }>();

function label(field: ObjectDetailField): string {
  return field.label ?? humanize(field.key);
}

function main(field: ObjectDetailField): string {
  const usage = field.usage;
  const key = usage?.usedKey || field.key;
  return formatFieldValue(props.record[key], {
    ...field,
    type: usage?.usedType ?? field.type,
  });
}
</script>

<template>
  <dl :class="opsStatGrid">
    <div
      v-for="field in fields"
      :key="field.key"
      data-stat
      class="flex min-w-0 flex-col gap-1 rounded-lg border border-surface-200 bg-surface-0 px-4 py-3 dark:border-surface-800 dark:bg-surface-900/60"
    >
      <dt
        class="truncate text-xs font-medium tracking-wide text-surface-500 uppercase dark:text-surface-400"
      >
        {{ label(field) }}
      </dt>
      <dd
        class="truncate text-2xl font-semibold text-surface-900 tabular-nums dark:text-surface-0"
      >
        <StatusBadge
          v-if="field.type === 'badge'"
          :value="valueFor(record, field)"
          :text="formatFieldValue(valueFor(record, field), field)"
          :severities="field.severities"
        />
        <BoolValue
          v-else-if="boolValue(valueFor(record, field), field.type) !== null"
          :value="boolValue(valueFor(record, field), field.type)!"
          class="text-base"
        />
        <template v-else>{{ main(field) }}</template>
      </dd>
      <dd v-if="field.usage && usagePercent(record, field) != null">
        <ProgressBar
          :value="usagePercent(record, field) ?? 0"
          :show-value="false"
          :aria-label="`${label(field)} usage`"
          :pt="{ value: usageToneClass(record, field) }"
          class="h-1.5 w-full"
        />
        <p
          class="mt-1 flex justify-between gap-2 text-xs text-surface-500 tabular-nums dark:text-surface-400"
        >
          <span class="truncate">{{ usageCaption(record, field) }}</span>
          <span>{{ usagePercent(record, field)?.toFixed(1) }}%</span>
        </p>
      </dd>
    </div>
  </dl>
</template>
