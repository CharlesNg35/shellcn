<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import {
  FieldType,
  type Field,
  type ResourceIdentity,
  type Row,
} from "@/types/projection";
import AppIcon from "@/components/AppIcon.vue";
import FormField from "./FormField.vue";
import { isVisible } from "./condition";
import { childPath, itemPath } from "./formContext";
import { midSentence } from "./layout";

// ArrayTable draws an array of objects as one row per item with its fields in
// columns, the way a database tool edits table columns. Each control keeps its
// own (visually hidden) label; the header is for sighted users.
const props = defineProps<{
  fields: Field[];
  items: unknown[];
  keys: (string | number)[];
  path: string;
  rowLabel: string;
  canRemove: boolean;
  connectionId?: string;
  resource?: ResourceIdentity | null;
  record?: Row | null;
}>();
const emit = defineEmits<{
  update: [index: number, key: string, value: unknown];
  remove: [index: number];
}>();

const narrow = new Set<string>([FieldType.Toggle]);
const columns = computed(() =>
  [
    ...props.fields.map((f) =>
      narrow.has(f.type)
        ? "minmax(3.75rem, auto)"
        : f.type === FieldType.Number || f.type === FieldType.Stepper
          ? "minmax(5rem, 0.6fr)"
          : "minmax(8rem, 1fr)",
    ),
    "2.25rem",
  ].join(" "),
);

function values(item: unknown): Record<string, unknown> {
  return (item ?? {}) as Record<string, unknown>;
}
</script>

<template>
  <div
    class="min-w-0 overflow-x-auto rounded-md border border-surface-200 dark:border-surface-800"
  >
    <div
      class="min-w-0"
      :style="{ display: 'grid', gridTemplateColumns: columns }"
    >
      <div
        v-for="f in fields"
        :key="f.key"
        aria-hidden="true"
        class="border-b border-surface-200 bg-surface-50 px-2 py-1.5 text-xs leading-tight font-medium text-surface-600 dark:border-surface-800 dark:bg-surface-900 dark:text-surface-300"
        :class="narrow.has(f.type) ? 'text-center' : ''"
        :title="f.help"
      >
        {{ f.label }}<span v-if="f.required" class="text-rose-500"> *</span>
      </div>
      <div
        aria-hidden="true"
        class="border-b border-surface-200 bg-surface-50 dark:border-surface-800 dark:bg-surface-900"
      />

      <div
        v-for="(item, index) in items"
        :key="keys[index]"
        role="group"
        :aria-label="`${rowLabel} ${index + 1}`"
        class="contents"
        data-test="array-table-row"
      >
        <div
          v-for="f in fields"
          :key="f.key"
          class="flex min-w-0 items-start border-b border-surface-100 px-1.5 py-1.5 dark:border-surface-800/60"
          :class="narrow.has(f.type) ? 'justify-center pt-2.5' : ''"
        >
          <FormField
            v-if="isVisible(f.visibleWhen, values(item))"
            :class="narrow.has(f.type) ? '' : 'w-full'"
            :field="f"
            :path="childPath(itemPath(path, index), f.key)"
            :model-value="values(item)[f.key]"
            :connection-id="connectionId"
            :resource="resource"
            :record="record"
            compact
            :label-context="`${midSentence(rowLabel)} ${index + 1}`"
            @update:model-value="emit('update', index, f.key, $event)"
          />
        </div>
        <div
          class="flex items-start justify-center border-b border-surface-100 py-1.5 dark:border-surface-800/60"
        >
          <Button
            type="button"
            severity="danger"
            variant="text"
            size="small"
            :disabled="!canRemove"
            :aria-label="`Remove ${rowLabel} ${index + 1}`"
            @click="emit('remove', index)"
          >
            <template #icon>
              <AppIcon
                :icon="{ type: 'lucide', value: 'trash-2' }"
                :size="15"
              />
            </template>
          </Button>
        </div>
      </div>
    </div>
  </div>
</template>
