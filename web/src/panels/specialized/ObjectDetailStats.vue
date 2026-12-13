<script setup lang="ts">
import { ref } from "vue";
import ProgressBar from "primevue/progressbar";
import { useBalancedGrid } from "@/composables/useBalancedGrid";
import type { ObjectDetailField, Row } from "@/types/projection";
import BoolValue from "../shared/BoolValue.vue";
import { isEmptyValue } from "../shared/severity";
import StatusBadge from "../shared/StatusBadge.vue";
import { opsStaleValue, opsStatGrid, opsStatTile } from "@/primevue/preset";
import StaleCaption from "../shared/StaleCaption.vue";
import { cn } from "@/utils/cn";
import {
  boolValue,
  formatFieldValue,
  humanize,
  usageCaption,
  usagePercent,
  usagePercentText,
  usageLevelText,
  usageToneClass,
  valueFor,
} from "./objectDetailFormat";

const props = defineProps<{
  fields: ObjectDetailField[];
  record: Row;
  stale?: boolean;
  staleCaption?: string;
}>();

const grid = ref<HTMLElement | null>(null);
const columns = useBalancedGrid(grid, () => props.fields.length);

function label(field: ObjectDetailField): string {
  return field.label ?? humanize(field.key);
}

function mainValue(field: ObjectDetailField): unknown {
  return props.record[field.usage?.usedKey || field.key];
}

function main(field: ObjectDetailField): string {
  const usage = field.usage;
  return formatFieldValue(mainValue(field), {
    ...field,
    type: usage?.usedType ?? field.type,
  });
}
</script>

<template>
  <dl ref="grid" :class="opsStatGrid" :style="columns">
    <div
      v-for="field in fields"
      :key="field.key"
      data-stat
      :class="cn(opsStatTile, 'flex min-w-0 flex-col gap-1 px-4 py-3')"
    >
      <dt
        :title="label(field)"
        class="line-clamp-2 text-xs font-medium tracking-wide text-surface-500 uppercase dark:text-surface-400"
      >
        {{ label(field) }}
      </dt>
      <dd
        :class="
          cn(
            'truncate text-2xl font-semibold text-surface-900 tabular-nums dark:text-surface-0',
            stale && opsStaleValue,
          )
        "
        :data-stale="stale || undefined"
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
        <span
          v-else-if="field.emptyText && isEmptyValue(mainValue(field))"
          class="text-base font-normal text-muted-color"
          >{{ field.emptyText }}</span
        >
        <template v-else>{{ main(field) }}</template>
      </dd>
      <dd
        v-if="field.usage && usagePercent(record, field) != null"
        :class="stale && opsStaleValue"
      >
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
          <span>
            <span
              v-if="usageLevelText(record, field)"
              :class="['font-medium', usageLevelText(record, field)!.class]"
              data-test="usage-level"
              >{{ usageLevelText(record, field)!.label }}</span
            >
            {{ usagePercentText(record, field) }}
          </span>
        </p>
      </dd>
      <dd v-if="stale"><StaleCaption :caption="staleCaption" /></dd>
    </div>
  </dl>
</template>
