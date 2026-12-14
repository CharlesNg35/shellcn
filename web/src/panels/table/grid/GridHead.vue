<script setup lang="ts">
import { useTemplateRef } from "vue";
import Checkbox from "primevue/checkbox";
import AppIcon from "@/components/AppIcon.vue";
import { gridClasses } from "@/primevue/preset";
import type { Column as ColumnSpec, SortKey } from "@/types/projection";
import { useGrid } from "./gridContext";
import { HEAD_CONTROL, useHeaderKeyboard } from "./useHeaderKeyboard";

const props = defineProps<{
  columns: ColumnSpec[];
  sort: SortKey[];
  allSelected: boolean;
  someSelected: boolean;
}>();
const emit = defineEmits<{
  sort: [field: string, multi: boolean];
  toggleAll: [checked: boolean];
  enterBody: [col: number];
}>();

const g = useGrid();

function sortIndex(field: string): number {
  return props.sort.findIndex((s) => s.field === field);
}

function ariaSort(
  col: ColumnSpec,
): "none" | "ascending" | "descending" | undefined {
  if (!col.sortable) return undefined;
  const s = props.sort.find((k) => k.field === col.key);
  if (!s) return "none";
  return s.desc ? "descending" : "ascending";
}

function onHeadClick(e: MouseEvent, col: ColumnSpec): void {
  if (!col.sortable) return;
  if ((e.target as Element | null)?.closest?.(HEAD_CONTROL)) return;
  emit("sort", col.key, e.ctrlKey || e.metaKey);
}

const row = useTemplateRef<HTMLElement>("row");
const headKeys = useHeaderKeyboard(row, {
  activate: (th, e) => {
    const col = columnOf(th);
    if (col?.sortable) {
      emit("sort", col.key, e.ctrlKey || e.metaKey);
      return true;
    }
    if (col || e.key !== " ") return false;
    th.querySelector<HTMLElement>("input")?.click();
    return true;
  },
  enterBody: (th) => emit("enterBody", Number(th.dataset.colIndex ?? 0)),
});

function columnOf(th: HTMLElement): ColumnSpec | undefined {
  const i = th.dataset.colIndex;
  return i === undefined ? undefined : props.columns[Number(i)];
}

function focusCell(col: number): void {
  headKeys.focusCell(`[data-col-index="${col}"]`);
}

defineExpose({ focusCell });
</script>

<template>
  <thead :class="gridClasses.thead">
    <tr
      ref="row"
      aria-rowindex="1"
      @keydown="headKeys.onKeydown"
      @focusin="headKeys.onFocusin"
    >
      <th
        v-if="g.selectable.value"
        v-bind="g.selectBinding.value.head"
        :class="gridClasses.headerCell"
        :style="g.selectBinding.value.style"
        data-head-cell
        scope="col"
      >
        <Checkbox
          binary
          :tabindex="-1"
          :model-value="allSelected"
          :indeterminate="someSelected && !allSelected"
          aria-label="Select all rows on this page"
          @update:model-value="emit('toggleAll', Boolean($event))"
        />
      </th>
      <th
        v-for="(col, i) in columns"
        :key="col.key"
        v-bind="g.columnBinding(col.key).head"
        :class="[
          gridClasses.headerCell,
          col.sortable ? 'cursor-pointer select-none' : '',
        ]"
        :style="g.columnBinding(col.key).style"
        :aria-sort="ariaSort(col)"
        :data-col-index="i"
        data-head-cell
        scope="col"
        @click="onHeadClick($event, col)"
      >
        <!-- Table cells cannot be size containers, so the header's own
             content box is the one narrow-header queries read. -->
        <div
          :class="[
            gridClasses.columnHeaderContent,
            '@container/th w-full min-w-0',
          ]"
        >
          <slot name="header" :col="col" />
          <span
            v-if="sortIndex(col.key) >= 0"
            class="flex shrink-0 items-center text-primary-600 dark:text-primary-400"
            data-test="sort-indicator"
          >
            <AppIcon
              :icon="{
                type: 'lucide',
                value: sort[sortIndex(col.key)]!.desc
                  ? 'arrow-down'
                  : 'arrow-up',
              }"
              :size="13"
            />
            <span v-if="sort.length > 1" class="text-[10px] tabular-nums">{{
              sortIndex(col.key) + 1
            }}</span>
          </span>
        </div>
      </th>
      <th
        v-if="g.showDelete.value"
        v-bind="g.deleteBinding.value.head"
        :class="gridClasses.headerCell"
        :style="g.deleteBinding.value.style"
        scope="col"
      >
        <span class="sr-only">Delete</span>
      </th>
      <th
        v-if="g.showDetail.value"
        v-bind="g.detailBinding.value.head"
        :class="gridClasses.headerCell"
        :style="g.detailBinding.value.style"
        scope="col"
      >
        <span class="sr-only">Details</span>
      </th>
      <th
        v-if="g.showMenu.value && g.inlineActions.value.length"
        v-bind="g.inlineBinding.value.head"
        :class="gridClasses.headerCell"
        :style="g.inlineBinding.value.style"
        scope="col"
      >
        <span class="sr-only">Actions</span>
      </th>
      <th
        v-if="g.showMenu.value"
        v-bind="g.menuBinding.value.head"
        :class="gridClasses.headerCell"
        :style="g.menuBinding.value.style"
        scope="col"
      >
        <span class="sr-only">Row menu</span>
      </th>
    </tr>
  </thead>
</template>
