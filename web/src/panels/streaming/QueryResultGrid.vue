<script setup lang="ts">
import { computed } from "vue";
import Column from "primevue/column";
import DataTable from "primevue/datatable";
import { cellText, cellTitle, type StatementResult } from "./queryResults";

const props = defineProps<{ result: StatementResult; label?: string }>();

// A plugin that forgets its own row cap must not be able to take the grid down.
const MAX_RESULT_ROWS = 5000;
const VIRTUAL_THRESHOLD = 100;
// Matches the passthrough preset's body cell: py-2 + text-sm line height + border.
const ROW_HEIGHT = 37;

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

function value(row: unknown, j: number): unknown {
  return (row as unknown[])[j];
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
      Showing the first {{ result.rowLimit ?? rows.length }} rows. The rest was
      not fetched — add a LIMIT or a narrower filter to see other rows.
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
      :virtual-scroller-options="virtualScroller"
      :aria-label="label ?? 'Query results'"
      class="min-h-0 flex-1 text-xs"
    >
      <Column v-for="(c, j) in result.columns" :key="`${c}-${j}`">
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
            :class="{ 'font-mono': typeof value(data, j) === 'object' }"
            :title="cellTitle(value(data, j))"
            >{{ cellText(value(data, j)) }}</span
          >
        </template>
      </Column>
      <template #empty>No rows.</template>
    </DataTable>
  </div>
</template>
