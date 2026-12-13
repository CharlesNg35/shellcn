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
  pinned: boolean;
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
    class="group/head flex min-w-0 flex-1 items-center gap-1 rounded-sm"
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
    <span class="min-w-0 truncate">{{ col.label }}</span>
    <span
      v-if="col.dataType"
      class="shrink-0 truncate text-[10px] font-normal text-surface-400 @max-lg:hidden"
      >{{ col.dataType }}</span
    >
    <AppIcon
      v-if="pinned"
      :icon="{ type: 'lucide', value: 'pin' }"
      :size="11"
      class="shrink-0 text-surface-400"
      aria-label="Pinned"
    />
    <span
      class="ml-auto flex shrink-0 items-center"
      :class="numeric ? 'mr-auto ml-0' : ''"
    >
      <Button
        v-if="filterable"
        type="button"
        size="small"
        variant="text"
        rounded
        :severity="filter ? undefined : 'secondary'"
        :aria-label="
          filter ? `Edit filter on ${col.label}` : `Filter ${col.label}`
        "
        :aria-pressed="Boolean(filter)"
        data-test="column-filter-button"
        :pt="{
          root: filter
            ? 'p-1 text-primary-600 dark:text-primary-400'
            : 'p-1 opacity-0 transition-opacity group-hover/head:opacity-100 focus-visible:opacity-100',
        }"
        @click.stop="emit('filter', $event)"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'filter' }" :size="12" />
      </Button>
      <Button
        type="button"
        size="small"
        variant="text"
        rounded
        severity="secondary"
        :aria-label="`Column options for ${col.label}`"
        aria-haspopup="menu"
        data-test="column-menu-button"
        :pt="{
          root: 'p-1 opacity-0 transition-opacity group-hover/head:opacity-100 focus-visible:opacity-100',
        }"
        @click.stop="emit('menu', $event)"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: 'ellipsis-vertical' }"
          :size="12"
        />
      </Button>
    </span>
  </span>
</template>
