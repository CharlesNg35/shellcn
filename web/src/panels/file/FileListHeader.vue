<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import Checkbox from "primevue/checkbox";
import AppIcon from "@/components/AppIcon.vue";
import type { FileSortKey } from "./fileTypes";
import { columnHeaderButtonClass } from "@/primevue/preset";
import { cn } from "@/utils/cn";

const props = defineProps<{
  sortKey: FileSortKey;
  sortDir: "asc" | "desc";
  selectable: boolean;
  allSelected: boolean;
  someSelected: boolean;
  showMode: boolean;
  showOwner: boolean;
}>();
const emit = defineEmits<{ sort: [key: FileSortKey]; "toggle-all": [] }>();

interface Column {
  key: FileSortKey;
  label: string;
  class: string;
  align?: "end";
}

// Widths and breakpoints match the row cells in FileEntryList.
const columns = computed<Column[]>(() => [
  { key: "name", label: "Name", class: "min-w-0 flex-1" },
  ...(props.showMode
    ? [
        {
          key: "mode" as const,
          label: "Permissions",
          class: "w-24 @max-2xl:hidden",
        },
      ]
    : []),
  ...(props.showOwner
    ? [{ key: "owner" as const, label: "Owner", class: "w-28 @max-2xl:hidden" }]
    : []),
  {
    key: "modified",
    label: "Modified",
    class: "w-32 @max-sm:hidden",
    align: "end",
  },
  { key: "size", label: "Size", class: "w-16", align: "end" },
]);

function label(col: Column): string {
  if (props.sortKey !== col.key) return `Sort by ${col.label.toLowerCase()}`;
  const now = props.sortDir === "asc" ? "ascending" : "descending";
  return `${col.label}, sorted ${now}. Reverse the order`;
}
</script>

<template>
  <div
    class="flex shrink-0 items-center border-b border-surface-200 bg-surface-0 text-xs dark:border-surface-800 dark:bg-surface-900"
    aria-label="Sort columns"
    role="toolbar"
  >
    <span v-if="selectable" class="flex shrink-0 items-center pl-3">
      <Checkbox
        :model-value="allSelected"
        :indeterminate="someSelected && !allSelected"
        binary
        aria-label="Select all"
        @update:model-value="emit('toggle-all')"
      />
    </span>
    <div class="flex min-w-0 flex-1 items-center gap-2 px-3 py-1">
      <span class="w-4 shrink-0" aria-hidden="true" />
      <Button
        v-for="col in columns"
        :key="col.key"
        type="button"
        text
        severity="secondary"
        size="small"
        :aria-label="label(col)"
        :pt="{
          root: cn(
            columnHeaderButtonClass,
            col.align === 'end' ? 'justify-end' : 'justify-start',
            col.class,
            sortKey === col.key && 'text-surface-800 dark:text-surface-100',
          ),
        }"
        @click="emit('sort', col.key)"
      >
        <span class="truncate">{{ col.label }}</span>
        <AppIcon
          v-if="sortKey === col.key"
          :icon="{
            type: 'lucide',
            value: sortDir === 'asc' ? 'arrow-up' : 'arrow-down',
          }"
          :size="12"
          class="shrink-0"
        />
      </Button>
    </div>
  </div>
</template>
