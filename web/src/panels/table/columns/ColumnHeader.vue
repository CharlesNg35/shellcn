<script setup lang="ts">
import { computed, ref } from "vue";
import Button from "primevue/button";
import AppIcon from "@/components/AppIcon.vue";
import type { ColumnFilter, Column as ColumnSpec } from "@/types/projection";
import { describeFilter } from "../filters/filterOps";

const props = defineProps<{
  col: ColumnSpec;
  numeric: boolean;
  primaryKey: boolean;
  foreignKey?: string;
  filter?: ColumnFilter;
  filterable: boolean;
  sortable?: boolean;
  sorted?: boolean;
}>();
const emit = defineEmits<{
  filter: [event: Event];
  menu: [event: Event];
  reorder: [fromKey: string];
}>();

const DRAG_TYPE = "application/x-shellcn-column";
const dropping = ref(false);

function onDragStart(e: DragEvent): void {
  e.dataTransfer?.setData(DRAG_TYPE, props.col.key);
  if (e.dataTransfer) e.dataTransfer.effectAllowed = "move";
}
function onDragOver(e: DragEvent): void {
  if (!e.dataTransfer?.types.includes(DRAG_TYPE)) return;
  e.preventDefault();
  dropping.value = true;
}
function onDrop(e: DragEvent): void {
  dropping.value = false;
  const from = e.dataTransfer?.getData(DRAG_TYPE);
  if (!from || from === props.col.key) return;
  e.preventDefault();
  emit("reorder", from);
}

const title = computed(() =>
  [
    props.col.label,
    props.col.dataType,
    props.primaryKey ? "primary key" : "",
    props.foreignKey ? `references ${props.foreignKey}` : "",
    props.filter ? `filtered: ${describeFilter(props.filter, "value")}` : "",
  ]
    .filter(Boolean)
    .join(" · "),
);
</script>

<template>
  <span
    class="flex min-w-0 flex-1 items-center gap-1 rounded-sm"
    :class="[
      numeric ? 'flex-row-reverse text-right' : '',
      dropping ? 'ring-2 ring-primary-500/60' : '',
    ]"
    :title="title"
    draggable="true"
    data-test="column-header"
    @dragstart="onDragStart"
    @dragover="onDragOver"
    @dragleave="dropping = false"
    @dragend="dropping = false"
    @drop="onDrop"
  >
    <!-- Name and type read in order even when a numeric header is reversed. -->
    <span class="flex min-w-0 items-center gap-1">
      <AppIcon
        v-if="primaryKey"
        :icon="{ type: 'lucide', value: 'key-round' }"
        :size="12"
        class="shrink-0 text-amber-500"
        aria-label="Primary key"
      />
      <AppIcon
        v-else-if="foreignKey"
        :icon="{ type: 'lucide', value: 'link-2' }"
        :size="12"
        class="shrink-0 text-sky-500"
        aria-label="Foreign key"
      />
      <span class="min-w-[2ch] truncate">{{ col.label }}</span>
      <span
        v-if="col.dataType"
        class="min-w-0 shrink-[4] truncate text-[10px] font-normal text-muted-color"
        >{{ col.dataType }}</span
      >
    </span>
    <Button
      v-if="filter"
      type="button"
      size="small"
      tabindex="-1"
      variant="text"
      rounded
      :aria-label="`Edit filter on ${col.label}`"
      aria-pressed="true"
      data-test="column-filter-button"
      :pt="{ root: 'shrink-0 p-0.5 text-primary-600 dark:text-primary-400' }"
      @click.stop="emit('filter', $event)"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'filter' }" :size="12" />
    </Button>
  </span>
  <!-- Hover tools overlay the header instead of reserving width in it; in a
       narrow header only the menu stays, so a click still sorts. -->
  <span
    class="pointer-events-none absolute inset-y-0 flex items-center gap-0.5 bg-surface-50 px-1 opacity-0 transition-opacity group-focus-within/th:pointer-events-auto group-focus-within/th:opacity-100 group-hover/th:pointer-events-auto group-hover/th:opacity-100 dark:bg-surface-900"
    :class="numeric ? 'left-0.5' : 'right-1.5'"
  >
    <AppIcon
      v-if="sortable && !sorted"
      :icon="{ type: 'lucide', value: 'arrow-up-down' }"
      :size="12"
      class="mx-0.5 text-muted-color @max-[6rem]/th:hidden"
      aria-hidden="true"
      data-test="sort-hint"
    />
    <Button
      v-if="filterable && !filter"
      type="button"
      size="small"
      tabindex="-1"
      variant="text"
      rounded
      severity="secondary"
      :aria-label="`Filter ${col.label}`"
      aria-pressed="false"
      data-test="column-filter-button"
      :pt="{ root: 'p-1 @max-[6rem]/th:hidden' }"
      @click.stop="emit('filter', $event)"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'filter' }" :size="12" />
    </Button>
    <Button
      type="button"
      size="small"
      tabindex="-1"
      variant="text"
      rounded
      severity="secondary"
      :aria-label="`Column options for ${col.label}`"
      aria-haspopup="menu"
      data-test="column-menu-button"
      :pt="{ root: 'p-0.5' }"
      @click.stop="emit('menu', $event)"
    >
      <AppIcon
        :icon="{ type: 'lucide', value: 'ellipsis-vertical' }"
        :size="12"
      />
    </Button>
  </span>
</template>
