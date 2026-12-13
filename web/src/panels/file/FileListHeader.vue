<script setup lang="ts">
import { ref } from "vue";
import Button from "primevue/button";
import Checkbox from "primevue/checkbox";
import AppIcon from "@/components/AppIcon.vue";
import type { FileSortKey } from "./fileTypes";
import type { FileColumn, FileColumnKey } from "./composables/useFileColumns";
import { columnHeaderButtonClass } from "@/primevue/preset";
import { cn } from "@/utils/cn";

const props = defineProps<{
  columns: FileColumn[];
  sortKey: FileSortKey;
  sortDir: "asc" | "desc";
  selectable: boolean;
  allSelected: boolean;
  someSelected: boolean;
}>();
const emit = defineEmits<{
  sort: [key: FileSortKey];
  "toggle-all": [];
  resize: [key: FileColumnKey, width: number];
  move: [key: FileColumnKey, before: FileColumnKey | null];
}>();

function label(col: FileColumn): string {
  if (props.sortKey !== col.sort) return `Sort by ${col.label.toLowerCase()}`;
  const now = props.sortDir === "asc" ? "ascending" : "descending";
  return `${col.label}, sorted ${now}. Reverse the order`;
}

function ariaSort(col: FileColumn): "ascending" | "descending" | "none" {
  if (props.sortKey !== col.sort) return "none";
  return props.sortDir === "asc" ? "ascending" : "descending";
}

// Resizing follows the pointer from the column's drawn width, which for the
// name column can be wider than its set width.
function startResize(event: PointerEvent, col: FileColumn): void {
  const handle = event.currentTarget as HTMLElement;
  handle.setPointerCapture(event.pointerId);
  const startX = event.clientX;
  const startWidth = Math.round(
    handle.parentElement?.getBoundingClientRect().width || col.width,
  );
  const onMove = (e: PointerEvent) =>
    emit("resize", col.key, startWidth + e.clientX - startX);
  const onUp = () => {
    handle.removeEventListener("pointermove", onMove);
    handle.removeEventListener("pointerup", onUp);
    handle.removeEventListener("pointercancel", onUp);
  };
  handle.addEventListener("pointermove", onMove);
  handle.addEventListener("pointerup", onUp);
  handle.addEventListener("pointercancel", onUp);
}

function resizeByKey(event: KeyboardEvent, col: FileColumn): void {
  const step = event.shiftKey ? 40 : 10;
  if (event.key === "ArrowLeft") emit("resize", col.key, col.width - step);
  else if (event.key === "ArrowRight")
    emit("resize", col.key, col.width + step);
  else return;
  event.preventDefault();
}

const dragging = ref<FileColumnKey | null>(null);
const over = ref<FileColumnKey | null>(null);

function onDragStart(event: DragEvent, col: FileColumn): void {
  dragging.value = col.key;
  event.dataTransfer?.setData("application/x-shellcn-column", col.key);
  if (event.dataTransfer) event.dataTransfer.effectAllowed = "move";
}

function onDragOver(event: DragEvent, col: FileColumn): void {
  if (!dragging.value || dragging.value === col.key) return;
  event.preventDefault();
  over.value = col.key;
}

function onDrop(event: DragEvent, col: FileColumn): void {
  if (!dragging.value) return;
  event.preventDefault();
  emit("move", dragging.value, col.key);
  dragging.value = null;
  over.value = null;
}

function onDragEnd(): void {
  dragging.value = null;
  over.value = null;
}
</script>

<template>
  <div
    role="row"
    aria-rowindex="1"
    class="grid shrink-0 items-stretch border-b border-surface-200 bg-surface-0 text-xs dark:border-surface-800 dark:bg-surface-900"
    :style="{ gridTemplateColumns: 'var(--file-cols)' }"
  >
    <div
      v-for="(col, i) in columns"
      :key="col.key"
      role="columnheader"
      :aria-sort="ariaSort(col)"
      :draggable="true"
      class="relative flex min-w-0 items-center py-1"
      :class="[
        i === 0 && selectable ? 'pl-2' : 'pl-3',
        'pr-3',
        col.align === 'end' ? 'justify-end' : '',
        over === col.key ? 'bg-primary-50 dark:bg-primary-500/10' : '',
        dragging === col.key ? 'opacity-50' : '',
      ]"
      @dragstart="onDragStart($event, col)"
      @dragover="onDragOver($event, col)"
      @dragleave="over === col.key && (over = null)"
      @drop="onDrop($event, col)"
      @dragend="onDragEnd"
    >
      <span
        v-if="i === 0 && selectable"
        class="mr-2 flex shrink-0 items-center"
      >
        <Checkbox
          :model-value="allSelected"
          :indeterminate="someSelected && !allSelected"
          binary
          aria-label="Select all"
          @update:model-value="emit('toggle-all')"
        />
      </span>
      <Button
        type="button"
        text
        severity="secondary"
        size="small"
        :aria-label="label(col)"
        :pt="{
          root: cn(
            columnHeaderButtonClass,
            'min-w-0',
            sortKey === col.sort && 'text-surface-800 dark:text-surface-100',
          ),
        }"
        @click="emit('sort', col.sort)"
      >
        <span class="truncate">{{ col.label }}</span>
        <AppIcon
          v-if="sortKey === col.sort"
          :icon="{
            type: 'lucide',
            value: sortDir === 'asc' ? 'arrow-up' : 'arrow-down',
          }"
          :size="12"
          class="shrink-0"
        />
      </Button>
      <span
        role="separator"
        aria-orientation="vertical"
        :aria-label="`Resize ${col.label} column`"
        :aria-valuenow="col.width"
        :aria-valuemin="col.min"
        tabindex="0"
        class="absolute inset-y-0 -right-1 z-10 w-2 cursor-col-resize touch-none after:absolute after:inset-y-1.5 after:left-1/2 after:w-px after:bg-surface-200 hover:after:bg-primary-400 focus-visible:outline-none focus-visible:after:w-0.5 focus-visible:after:bg-primary-500 dark:after:bg-surface-700"
        @pointerdown.prevent="startResize($event, col)"
        @keydown="resizeByKey($event, col)"
        @click.stop
      />
    </div>
  </div>
</template>
