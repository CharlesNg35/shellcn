<script setup lang="ts">
import { computed } from "vue";
import { useVirtualRows } from "@/composables/useVirtualRows";
import { gridClasses } from "@/primevue/preset";
import type { Column as ColumnSpec, Row } from "@/types/projection";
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

defineExpose({ scrollToIndex });
</script>

<template>
  <tbody>
    <tr v-if="padTop" aria-hidden="true" :style="{ height: `${padTop}px` }" />
    <template v-for="v in visible" :key="g.rid(rows[v.index]!)">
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
        :lite="scrolling"
      />
    </template>
    <tr
      v-if="padBottom"
      aria-hidden="true"
      :style="{ height: `${padBottom}px` }"
    />
    <tr v-if="!rows.length">
      <td :colspan="colCount" :class="gridClasses.emptyMessageCell">
        {{ emptyText }}
      </td>
    </tr>
  </tbody>
</template>
