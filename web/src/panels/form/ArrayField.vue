<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import type { Field, ResourceIdentity, Row } from "@/types/projection";
import ArrayTable from "./ArrayTable.vue";
import FieldGroup from "./FieldGroup.vue";
import { midSentence } from "./layout";
import FormField from "./FormField.vue";
import AppIcon from "@/components/AppIcon.vue";
import { defaultForField } from "./defaults";
import { itemPath } from "./formContext";
import { useRowKeys } from "./useRowKeys";

const props = defineProps<{
  field: Field;
  modelValue: unknown;
  path: string;
  connectionId?: string;
  resource?: ResourceIdentity | null;
  record?: Row | null;
  labelledBy?: string;
}>();
const emit = defineEmits<{ "update:modelValue": [value: unknown[]] }>();

const items = computed(() =>
  Array.isArray(props.modelValue) ? props.modelValue : [],
);
const rows = useRowKeys(computed(() => items.value.length));
const item = computed(() => props.field.item);
const isObjectItem = computed(() => item.value?.type === "object");
const rowLabel = computed(() => props.field.itemLabel ?? "Item");
const tabular = computed(
  () => props.field.layout === "table" && isObjectItem.value,
);
const addLabel = computed(() => {
  if (props.field.addLabel) return props.field.addLabel;
  return `Add ${midSentence(rowLabel.value)}`;
});
const atMax = computed(
  () =>
    Boolean(props.field.maxItems) &&
    items.value.length >= (props.field.maxItems ?? 0),
);
const atMin = computed(() => items.value.length <= (props.field.minItems ?? 0));

function add(): void {
  if (!item.value || atMax.value) return;
  rows.append();
  emit("update:modelValue", [
    ...items.value,
    defaultForField(item.value, {
      resource: props.resource,
      record: props.record,
    }),
  ]);
}
function removeAt(index: number): void {
  rows.removeAt(index);
  emit(
    "update:modelValue",
    items.value.filter((_, i) => i !== index),
  );
}
function move(from: number, to: number): void {
  if (to < 0 || to >= items.value.length || from === to) return;
  rows.move(from, to);
  const next = items.value.slice();
  next.splice(to, 0, ...next.splice(from, 1));
  emit("update:modelValue", next);
}
function setObject(index: number, key: string, value: unknown): void {
  const next = items.value.slice();
  next[index] = {
    ...((next[index] ?? {}) as Record<string, unknown>),
    [key]: value,
  };
  emit("update:modelValue", next);
}
function setScalar(index: number, value: unknown): void {
  const next = items.value.slice();
  next[index] = value;
  emit("update:modelValue", next);
}
</script>

<template>
  <div
    role="group"
    :aria-labelledby="labelledBy"
    class="@container flex min-w-0 flex-col gap-2"
  >
    <p v-if="!items.length" class="text-xs text-muted-color">
      No {{ rowLabel.toLowerCase() }}s yet.
    </p>

    <ArrayTable
      v-if="tabular && items.length"
      :fields="item?.fields ?? []"
      :items="items"
      :keys="rows.keys.value"
      :path="path"
      :row-label="rowLabel"
      :can-remove="!atMin"
      :connection-id="connectionId"
      :resource="resource"
      :record="record"
      @update="setObject"
      @remove="removeAt"
      @move="move"
    />

    <div
      v-for="(row, index) in tabular ? [] : items"
      :key="rows.keys.value[index]"
      class="flex min-w-0 items-start gap-2 rounded-md border border-surface-200 p-2 motion-safe:transition-colors @md:p-3 dark:border-surface-800"
    >
      <div
        class="min-w-0 flex-1"
        role="group"
        :aria-label="`${rowLabel} ${index + 1}`"
      >
        <FieldGroup
          v-if="isObjectItem && item"
          :fields="item.fields ?? []"
          :values="(row ?? {}) as Record<string, unknown>"
          :path="itemPath(path, index)"
          :connection-id="connectionId"
          :resource="resource"
          :record="record"
          @update="(key, value) => setObject(index, key, value)"
        />
        <FormField
          v-else-if="item"
          :field="{ ...item, label: `${rowLabel} ${index + 1}` }"
          :path="itemPath(path, index)"
          :model-value="row"
          :connection-id="connectionId"
          :resource="resource"
          :record="record"
          hide-label
          @update:model-value="(value) => setScalar(index, value)"
        />
      </div>
      <Button
        type="button"
        severity="danger"
        variant="text"
        class="shrink-0"
        :disabled="atMin"
        :aria-label="`Remove ${rowLabel} ${index + 1}`"
        @click="removeAt(index)"
      >
        <template #icon>
          <AppIcon :icon="{ type: 'lucide', value: 'trash-2' }" :size="15" />
        </template>
      </Button>
    </div>

    <div>
      <Button
        type="button"
        severity="secondary"
        size="small"
        class="max-w-full whitespace-normal!"
        :disabled="atMax"
        :label="addLabel"
        @click="add"
      >
        <template #icon>
          <AppIcon :icon="{ type: 'lucide', value: 'plus' }" :size="14" />
        </template>
      </Button>
    </div>
  </div>
</template>
