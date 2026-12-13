<script setup lang="ts">
import type { MetricUsage, Row } from "@/types/projection";
import { opsStaleValue } from "@/primevue/preset";
import ObjectDetailFieldRow from "../../specialized/ObjectDetailFieldRow.vue";
import StaleCaption from "../../shared/StaleCaption.vue";

defineProps<{
  fields: MetricUsage[];
  values: Row;
  stale?: boolean;
  staleCaption?: string;
}>();
</script>

<template>
  <div
    class="rounded-lg border border-surface-200 bg-surface-0 dark:border-surface-800 dark:bg-surface-950"
  >
    <dl
      class="@container"
      :class="stale && opsStaleValue"
      :data-stale="stale || undefined"
    >
      <ObjectDetailFieldRow
        v-for="field in fields"
        :key="field.key"
        :field="field"
        :record="values"
      />
    </dl>
    <StaleCaption v-if="stale" class="px-3 pb-2" :caption="staleCaption" />
  </div>
</template>
