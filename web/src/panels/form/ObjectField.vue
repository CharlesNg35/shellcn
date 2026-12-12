<script setup lang="ts">
import { computed } from "vue";
import type { Field, ResourceIdentity, Row } from "@/types/projection";
import FieldGroup from "./FieldGroup.vue";

const props = defineProps<{
  field: Field;
  modelValue: unknown;
  path: string;
  connectionId?: string;
  resource?: ResourceIdentity | null;
  record?: Row | null;
  labelledBy?: string;
}>();
const emit = defineEmits<{
  "update:modelValue": [value: Record<string, unknown>];
}>();

const objectValue = computed(
  () => (props.modelValue ?? {}) as Record<string, unknown>,
);

function set(key: string, value: unknown): void {
  emit("update:modelValue", { ...objectValue.value, [key]: value });
}
</script>

<template>
  <div
    role="group"
    :aria-labelledby="labelledBy"
    class="flex min-w-0 flex-col gap-4 rounded-md border border-surface-200 p-3 dark:border-surface-800"
  >
    <FieldGroup
      :fields="field.fields ?? []"
      :values="objectValue"
      :path="path"
      :connection-id="connectionId"
      :resource="resource"
      :record="record"
      @update="set"
    />
  </div>
</template>
