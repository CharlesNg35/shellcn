<script setup lang="ts">
import Button from "primevue/button";
import AppIcon from "@/components/AppIcon.vue";
import type { ObjectDetailField, Row } from "@/types/projection";
import EmptyValue from "../shared/EmptyValue.vue";
import { isEmptyValue } from "../shared/severity";
import { formatFieldValue, humanize, valueFor } from "./objectDetailFormat";

// A flat, wrapping strip of short facts (name, platform, uptime…): no card and
// no section heading, so a summary reads in one line above the live panels.
const props = defineProps<{
  fields: ObjectDetailField[];
  record: Row;
  copiedKey?: string | null;
}>();
const emit = defineEmits<{ copy: [field: ObjectDetailField] }>();

function label(field: ObjectDetailField): string {
  return field.label ?? humanize(field.key);
}

function text(field: ObjectDetailField): string | null {
  const value = valueFor(props.record, field);
  return isEmptyValue(value) ? null : formatFieldValue(value, field);
}
</script>

<template>
  <dl
    class="flex flex-wrap items-start gap-x-8 gap-y-3"
    data-test="object-detail-facts"
  >
    <div
      v-for="field in fields"
      :key="field.key"
      class="flex min-w-0 flex-col gap-0.5"
      data-field
    >
      <dt class="text-xs text-muted-color">
        {{ label(field) }}
      </dt>
      <dd
        class="m-0 flex min-w-0 items-center gap-1 text-sm font-medium text-surface-900 dark:text-surface-100"
      >
        <span v-if="text(field) !== null" class="truncate">{{
          text(field)
        }}</span>
        <EmptyValue v-else />
        <Button
          v-if="field.copy && text(field) !== null"
          type="button"
          text
          rounded
          severity="secondary"
          size="small"
          class="-my-1"
          :aria-label="`Copy ${label(field)}`"
          @click="emit('copy', field)"
        >
          <AppIcon
            :icon="{
              type: 'lucide',
              value: copiedKey === field.key ? 'check' : 'copy',
            }"
            :size="12"
          />
        </Button>
      </dd>
    </div>
  </dl>
</template>
