<script setup lang="ts">
import Button from "primevue/button";
import Checkbox from "primevue/checkbox";
import InputText from "primevue/inputtext";
import AppIcon from "@/components/AppIcon.vue";
import { newRow, type KeyValueRow } from "./httpRequestModel";

const props = defineProps<{
  rows: readonly KeyValueRow[];
  noun: string;
  keyPlaceholder?: string;
}>();

const emit = defineEmits<{ "update:rows": [rows: KeyValueRow[]] }>();

function patch(id: number, change: Partial<KeyValueRow>): void {
  emit(
    "update:rows",
    props.rows.map((row) => (row.id === id ? { ...row, ...change } : row)),
  );
}

function remove(id: number): void {
  emit(
    "update:rows",
    props.rows.filter((row) => row.id !== id),
  );
}

function add(): void {
  emit("update:rows", [...props.rows, newRow()]);
}
</script>

<template>
  <div class="space-y-2">
    <p
      v-if="!rows.length"
      class="text-sm text-surface-500 dark:text-surface-400"
    >
      No {{ noun }}s.
    </p>
    <div
      v-for="(row, index) in rows"
      :key="row.id"
      class="grid grid-cols-[1.25rem_minmax(0,1fr)_minmax(0,1fr)_2rem] items-center gap-2"
      :data-test="`${noun}-row`"
    >
      <Checkbox
        :model-value="row.enabled"
        binary
        :input-id="`${noun}-${row.id}-enabled`"
        :aria-label="`Enable ${noun} ${index + 1}`"
        @update:model-value="patch(row.id, { enabled: Boolean($event) })"
      />
      <InputText
        :model-value="row.key"
        :placeholder="keyPlaceholder ?? 'Name'"
        class="min-w-0"
        :class="{ 'opacity-60': !row.enabled }"
        :aria-label="`${noun} ${index + 1} name`"
        @update:model-value="patch(row.id, { key: $event ?? '' })"
      />
      <InputText
        :model-value="row.value"
        placeholder="Value"
        class="min-w-0"
        :class="{ 'opacity-60': !row.enabled }"
        :aria-label="`${noun} ${index + 1} value`"
        @update:model-value="patch(row.id, { value: $event ?? '' })"
      />
      <Button
        type="button"
        variant="text"
        rounded
        severity="secondary"
        size="small"
        :aria-label="`Remove ${noun} ${index + 1}`"
        @click="remove(row.id)"
      >
        <template #icon>
          <AppIcon :icon="{ type: 'lucide', value: 'x' }" :size="14" />
        </template>
      </Button>
    </div>
    <Button
      type="button"
      size="small"
      severity="secondary"
      variant="text"
      @click="add"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'plus' }" :size="14" />
      Add {{ noun }}
    </Button>
  </div>
</template>
