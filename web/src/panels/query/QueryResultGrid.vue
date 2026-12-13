<script setup lang="ts">
import { computed } from "vue";
import Column from "primevue/column";
import DataTable from "primevue/datatable";
import { cellTitle, type StatementResult } from "./queryResults";
import {
  cellKind,
  displayCell,
  isRightAligned,
  type CellKind,
} from "./resultCells";

const props = defineProps<{ result: StatementResult; label?: string }>();

// A plugin that forgets its own row cap must not be able to take the grid down.
const MAX_RESULT_ROWS = 5000;
const VIRTUAL_THRESHOLD = 100;
// Matches the dense body cell below: py-1 + text-xs line height + border.
const ROW_HEIGHT = 25;

const rows = computed(() => props.result.rows);
const capped = computed(() => rows.value.length > MAX_RESULT_ROWS);
const displayRows = computed(() =>
  capped.value ? rows.value.slice(0, MAX_RESULT_ROWS) : rows.value,
);
const virtualScroller = computed(() =>
  displayRows.value.length > VIRTUAL_THRESHOLD
    ? { itemSize: ROW_HEIGHT }
    : undefined,
);
const kinds = computed<CellKind[]>(() =>
  props.result.columns.map((_, j) =>
    cellKind(
      props.result.columnTypes?.[j],
      (rows.value.find((r) => r[j] !== null && r[j] !== undefined) ?? [])[j],
    ),
  ),
);

function value(row: unknown, j: number): unknown {
  return (row as unknown[])[j];
}

// Local pass-through replaces the preset's cell classes, so the borders and
// colours are restated here around the denser padding.
const HEADER_CELL =
  "relative border-r border-b border-surface-200 px-3 py-1.5 text-left text-xs font-medium whitespace-nowrap text-surface-500 shadow-[inset_0_-1px_0_var(--p-surface-200)] dark:border-surface-800 dark:shadow-[inset_0_-1px_0_var(--p-surface-800)]";
const BODY_CELL =
  "border-r border-b border-surface-100 px-3 py-1 whitespace-nowrap text-surface-700 dark:border-surface-800/60 dark:text-surface-200";

// Takes up the spare width so data columns keep their content width.
const fillerPt = {
  headerCell: {
    class:
      "w-full border-b border-surface-200 shadow-[inset_0_-1px_0_var(--p-surface-200)] dark:border-surface-800 dark:shadow-[inset_0_-1px_0_var(--p-surface-800)]",
    "aria-hidden": "true",
  },
  bodyCell: {
    class: "w-full border-b border-surface-100 dark:border-surface-800/60",
    "aria-hidden": "true",
  },
};

function cellPt(j: number) {
  const right = isRightAligned(kinds.value[j]);
  return {
    headerCell: { class: `${HEADER_CELL} ${right ? "text-right" : ""}` },
    bodyCell: {
      class: `${BODY_CELL} ${right ? "text-right tabular-nums" : ""}`,
    },
    columnResizer: {
      class:
        "absolute top-0 right-0 z-10 h-full w-1.5 cursor-col-resize hover:bg-primary-500/40",
    },
    columnHeaderContent: { class: right ? "justify-end" : "" },
  };
}
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col overflow-hidden">
    <p
      v-if="result.truncated"
      role="status"
      data-test="query-result-limited"
      class="shrink-0 border-b border-amber-300 bg-amber-50 px-3 py-1.5 text-xs text-amber-800 dark:border-amber-700 dark:bg-amber-950 dark:text-amber-200"
    >
      Showing the first {{ result.rowLimit ?? rows.length }} rows. The rest is
      not shown — add a LIMIT or a narrower filter to see other rows.
    </p>
    <p
      v-else-if="capped"
      role="status"
      data-test="query-result-truncated"
      class="shrink-0 border-b border-surface-200 px-3 py-1.5 text-xs text-surface-500 dark:border-surface-800"
    >
      Showing the first {{ MAX_RESULT_ROWS }} of {{ rows.length }} rows.
    </p>
    <DataTable
      :value="displayRows"
      size="small"
      scrollable
      scroll-height="flex"
      resizable-columns
      column-resize-mode="expand"
      removable-sort
      :virtual-scroller-options="virtualScroller"
      :aria-label="label ?? 'Query results'"
      class="min-h-0 flex-1 !rounded-none !border-0 text-xs"
    >
      <Column
        v-for="(c, j) in result.columns"
        :key="`${c}-${j}`"
        :field="String(j)"
        sortable
        :pt="cellPt(j)"
      >
        <template #header>
          <span class="flex min-w-0 flex-col leading-tight">
            <span class="truncate">{{ c }}</span>
            <span
              v-if="result.columnTypes?.[j]"
              data-test="query-column-type"
              class="truncate text-[10px] font-normal text-surface-400"
              >{{ result.columnTypes[j] }}</span
            >
          </span>
        </template>
        <template #body="{ data }">
          <span
            v-if="value(data, j) === null || value(data, j) === undefined"
            data-test="query-cell-null"
            class="rounded bg-surface-100 px-1 text-[10px] text-surface-500 italic dark:bg-surface-800 dark:text-surface-400"
            title="NULL"
            >NULL</span
          >
          <span
            v-else
            class="block max-w-96 truncate"
            :class="{
              'font-mono': kinds[j] === 'json' || kinds[j] === 'binary',
              'text-sky-700 dark:text-sky-300': kinds[j] === 'bool',
            }"
            :title="cellTitle(value(data, j))"
            >{{ displayCell(value(data, j), kinds[j]) }}</span
          >
        </template>
      </Column>
      <Column v-if="result.columns.length" :pt="fillerPt" />
      <template #empty>
        <span class="text-xs">No rows.</span>
      </template>
    </DataTable>
  </div>
</template>
