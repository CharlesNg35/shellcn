<script setup lang="ts">
import { computed } from "vue";
import Tag from "primevue/tag";
import type { Severity } from "@/types/projection";
import { isEmptyValue, severityFor } from "./severity";

const props = defineProps<{
  value: unknown;
  severities?: Record<string, Severity>;
  // text overrides the displayed label (a formatted value) while the raw value
  // still picks the severity.
  text?: string;
}>();

const label = computed(() => props.text ?? String(props.value));
</script>

<template>
  <span
    v-if="isEmptyValue(value)"
    class="text-surface-400 dark:text-surface-500"
    aria-label="No value"
    >—</span
  >
  <Tag
    v-else
    rounded
    :severity="severityFor(severities, value)"
    :value="label"
    :title="label"
  />
</template>
