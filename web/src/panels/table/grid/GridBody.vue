<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { FIRST_PAINT_ROWS, useVirtualRows } from "@/composables/useVirtualRows";
import { gridClasses } from "@/primevue/preset";
import type { Column as ColumnSpec, Row } from "@/types/projection";
import type { TreeItem } from "../tree/flattenTree";
import GridRow from "./GridRow.vue";
import { useGrid } from "./gridContext";

const props = defineProps<{
  rows: Row[];
  columns: ColumnSpec[];
  // Absolute index of the first row, for aria-rowindex across pages.
  first: number;
  selectedIds: ReadonlySet<string>;
  menuRid: string | null;
  rowHeight: number;
  virtual: boolean;
  colCount: number;
  emptyText: string;
  scroller: () => HTMLElement | null | undefined;
  // In a tree grid, the tree position of each row, index for index.
  tree?: readonly TreeItem[] | null;
}>();

const g = useGrid();

// Only this component re-renders as the window moves; rows whose props are
// unchanged are skipped, so a scroll step mounts just the rows coming in.
const { visible, padTop, padBottom, scrolling, scrollToIndex } = useVirtualRows(
  {
    scroller: props.scroller,
    count: computed(() => props.rows.length),
    rowHeight: computed(() => props.rowHeight),
    enabled: computed(() => props.virtual),
  },
);

const editing = computed(() => g.editor.editing.value);

// When a page longer than a screenful is replaced wholesale (first open, next
// page, a new sort), rows mount bare and gain their buttons a few at a time,
// a batch per frame, so neither step is a long task. A refresh that keeps the
// first row patches as usual.
const SETTLE_BATCH = 12;
const settled = ref(Infinity);
let frame = 0;
let timer: ReturnType<typeof setTimeout> | undefined;
function stopSettling(): void {
  cancelAnimationFrame(frame);
  clearTimeout(timer);
}
function settleNext(): void {
  frame = requestAnimationFrame(() => {
    timer = setTimeout(() => {
      settled.value += SETTLE_BATCH;
      if (settled.value < visible.value.length) settleNext();
      else settled.value = Infinity;
    });
  });
}
watch(
  () => (props.rows[0] ? g.rid(props.rows[0]) : ""),
  (head, prev) => {
    if (!head || head === prev || props.rows.length <= FIRST_PAINT_ROWS) return;
    stopSettling();
    settled.value = 0;
    settleNext();
  },
  { flush: "sync", immediate: true },
);
onBeforeUnmount(stopSettling);

defineExpose({ scrollToIndex });
</script>

<template>
  <tbody>
    <tr v-if="padTop" aria-hidden="true" :style="{ height: `${padTop}px` }" />
    <template v-for="(v, i) in visible" :key="g.rid(rows[v.index]!)">
      <GridRow
        v-if="rows[v.index]"
        :row="rows[v.index]!"
        :rid="g.rid(rows[v.index]!)"
        :position="first + v.index + 2"
        :columns="columns"
        :selected="selectedIds.has(g.rid(rows[v.index]!))"
        :menu-open="menuRid === g.rid(rows[v.index]!)"
        :editing-key="
          editing && editing.rid === g.rid(rows[v.index]!) ? editing.key : null
        "
        :height="virtual ? rowHeight : undefined"
        :lite="scrolling || i >= settled"
        :level="tree?.[v.index]?.level"
        :set-size="tree?.[v.index]?.setSize"
        :pos-in-set="tree?.[v.index]?.posInSet"
        :expandable="tree?.[v.index]?.expandable"
        :expanded="tree?.[v.index]?.expanded"
        :tree-loading="tree?.[v.index]?.loading"
        :more-of="tree?.[v.index]?.moreOf"
      />
    </template>
    <tr
      v-if="padBottom"
      aria-hidden="true"
      :style="{ height: `${padBottom}px` }"
    />
    <tr v-if="!rows.length">
      <td :colspan="colCount" :class="gridClasses.gridEmptyCell">
        <div :class="gridClasses.gridEmptyMessage">{{ emptyText }}</div>
      </td>
    </tr>
  </tbody>
</template>
