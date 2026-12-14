<script setup lang="ts">
import { computed, markRaw, ref, toRaw, useTemplateRef } from "vue";
import Button from "primevue/button";
import AppIcon from "@/components/AppIcon.vue";
import { useVirtualRows } from "@/composables/useVirtualRows";
import ColumnResizeHandle from "../table/columns/ColumnResizeHandle.vue";
import { useHeaderKeyboard } from "../table/grid/useHeaderKeyboard";
import { cellTitle, type StatementResult } from "./queryResults";
import { cellKind, displayCell, isRightAligned } from "./resultCells";
import {
  RESULT_MIN_COLUMN_PX,
  useResultColumns,
  type ResultColumn,
} from "./useResultColumns";

const props = defineProps<{
  result: StatementResult;
  label?: string;
  fetching?: boolean;
}>();

const emit = defineEmits<{ "fetch-more": [cursor: string] }>();

// A plugin that forgets its own row cap must not be able to take the grid down.
const MAX_RESULT_ROWS = 5000;
const VIRTUAL_THRESHOLD = 100;
// Matches the dense body cell below: py-1 + text-xs line height + border.
const ROW_HEIGHT = 25;

// Rows are read, never mutated, so they stay plain arrays: no proxy per row
// or per cell however large the result.
const rows = computed(() => markRaw(toRaw(props.result.rows)));
const capped = computed(() => rows.value.length > MAX_RESULT_ROWS);
const displayRows = computed<readonly (readonly unknown[])[]>(() =>
  capped.value ? rows.value.slice(0, MAX_RESULT_ROWS) : rows.value,
);

const columns = computed<ResultColumn[]>(() =>
  props.result.columns.map((name, j) => {
    const type = props.result.columnTypes?.[j];
    const sample = rows.value.find(
      (r) => r[j] !== null && r[j] !== undefined,
    )?.[j];
    return { name, type, kind: cellKind(type, sample) };
  }),
);

const { widths, resize, autofit, cycleSort, sortOf, order } = useResultColumns(
  columns,
  displayRows,
);
const tableWidth = computed(() => widths.value.reduce((a, b) => a + b, 0));

const scroller = useTemplateRef<HTMLElement>("scroller");
const { visible, padTop, padBottom } = useVirtualRows({
  scroller: () => scroller.value,
  count: computed(() => displayRows.value.length),
  rowHeight: ref(ROW_HEIGHT),
  enabled: computed(() => displayRows.value.length > VIRTUAL_THRESHOLD),
});

function rowAt(i: number): readonly unknown[] {
  return displayRows.value[order.value[i]!]!;
}

const headRow = useTemplateRef<HTMLElement>("headRow");
const headKeys = useHeaderKeyboard(headRow, {
  activate: (th, e) => {
    cycleSort(Number(th.dataset.colIndex), e.ctrlKey || e.metaKey);
    return true;
  },
});

const HEADER_CELL =
  "group/qh relative cursor-pointer border-r border-b border-surface-200 bg-surface-50 px-3 py-1.5 text-left align-bottom text-xs font-medium whitespace-nowrap text-muted-color shadow-[inset_0_-1px_0_var(--p-surface-200)] outline-none select-none hover:text-surface-700 focus-visible:shadow-[inset_0_0_0_2px_var(--p-primary-500)] dark:border-surface-800 dark:bg-surface-900 dark:shadow-[inset_0_-1px_0_var(--p-surface-800)] dark:hover:text-surface-200";
const BODY_CELL =
  "overflow-hidden border-r border-b border-surface-100 px-3 py-1 whitespace-nowrap text-surface-700 dark:border-surface-800/60 dark:text-surface-200";
const FILLER_HEAD =
  "border-b border-surface-200 bg-surface-50 shadow-[inset_0_-1px_0_var(--p-surface-200)] dark:border-surface-800 dark:bg-surface-900 dark:shadow-[inset_0_-1px_0_var(--p-surface-800)]";
const FILLER_CELL = "border-b border-surface-100 dark:border-surface-800/60";
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col overflow-hidden">
    <div
      v-if="result.truncated && result.cursor"
      role="status"
      data-test="query-result-more"
      class="flex shrink-0 items-center gap-3 border-b border-surface-200 px-3 py-1 text-xs text-muted-color dark:border-surface-800"
    >
      <span>
        Showing the first {{ rows.length.toLocaleString() }} rows. The rest
        waits in the open transaction.
      </span>
      <Button
        type="button"
        text
        size="small"
        :label="
          fetching
            ? 'Loading…'
            : `Load ${(result.rowLimit ?? rows.length).toLocaleString()} more`
        "
        :disabled="fetching"
        data-test="query-result-load-more"
        @click="emit('fetch-more', result.cursor)"
      />
    </div>
    <p
      v-else-if="result.truncated"
      role="status"
      data-test="query-result-limited"
      class="shrink-0 border-b border-amber-300 bg-amber-50 px-3 py-1.5 text-xs text-amber-800 dark:border-amber-700 dark:bg-amber-950 dark:text-amber-200"
    >
      Showing the first {{ rows.length.toLocaleString() }} rows. The rest is not
      shown — add a LIMIT or a narrower filter to see other rows.
    </p>
    <p
      v-else-if="capped"
      role="status"
      data-test="query-result-truncated"
      class="shrink-0 border-b border-surface-200 px-3 py-1.5 text-xs text-muted-color dark:border-surface-800"
    >
      Showing the first {{ MAX_RESULT_ROWS }} of {{ rows.length }} rows.
    </p>
    <div
      ref="scroller"
      data-test="query-result-scroller"
      class="min-h-0 flex-1 overflow-auto [overflow-anchor:none]"
    >
      <table
        :aria-label="label ?? 'Query results'"
        :aria-rowcount="displayRows.length + 1"
        class="min-w-full table-fixed border-separate border-spacing-0 text-xs"
        :style="{ width: `${tableWidth}px` }"
      >
        <colgroup>
          <col v-for="(w, j) in widths" :key="j" :style="{ width: `${w}px` }" />
          <col />
        </colgroup>
        <thead class="sticky top-0 z-10">
          <tr
            ref="headRow"
            aria-rowindex="1"
            @keydown="headKeys.onKeydown"
            @focusin="headKeys.onFocusin"
          >
            <th
              v-for="(c, j) in columns"
              :key="`${c.name}-${j}`"
              scope="col"
              :data-col-index="j"
              data-head-cell
              :aria-sort="sortOf(j)"
              :class="[HEADER_CELL, isRightAligned(c.kind) && 'text-right']"
              @click="cycleSort(j, $event.ctrlKey || $event.metaKey)"
            >
              <span
                class="flex min-w-0 items-end gap-1"
                :class="isRightAligned(c.kind) && 'flex-row-reverse'"
              >
                <span class="flex min-w-0 flex-col leading-tight">
                  <span class="truncate">{{ c.name }}</span>
                  <span
                    v-if="c.type"
                    data-test="query-column-type"
                    class="truncate text-[10px] font-normal text-muted-color"
                    >{{ c.type }}</span
                  >
                </span>
                <AppIcon
                  v-if="sortOf(j) !== 'none'"
                  :icon="{
                    type: 'lucide',
                    value:
                      sortOf(j) === 'ascending' ? 'arrow-up' : 'arrow-down',
                  }"
                  :size="12"
                  aria-hidden="true"
                  data-test="query-sort-indicator"
                  class="shrink-0 text-primary-600 dark:text-primary-400"
                />
              </span>
              <ColumnResizeHandle
                :label="c.name"
                :width="widths[j]!"
                :min="RESULT_MIN_COLUMN_PX"
                @resize="resize(j, $event)"
                @autofit="autofit(j)"
              />
            </th>
            <th v-if="columns.length" aria-hidden="true" :class="FILLER_HEAD" />
          </tr>
        </thead>
        <tbody>
          <tr
            v-if="padTop"
            aria-hidden="true"
            :style="{ height: `${padTop}px` }"
          />
          <tr
            v-for="v in visible"
            :key="order[v.index]"
            :aria-rowindex="v.index + 2"
            class="hover:bg-surface-50 dark:hover:bg-surface-900/60"
          >
            <td
              v-for="(c, j) in columns"
              :key="j"
              :class="[
                BODY_CELL,
                isRightAligned(c.kind) && 'text-right tabular-nums',
              ]"
            >
              <span
                v-if="
                  rowAt(v.index)[j] === null || rowAt(v.index)[j] === undefined
                "
                data-test="query-cell-null"
                class="rounded bg-surface-100 px-1 text-[10px] text-surface-600 italic dark:bg-surface-800 dark:text-surface-400"
                title="NULL"
                >NULL</span
              >
              <span
                v-else
                class="block truncate"
                :class="{
                  'font-mono': c.kind === 'json' || c.kind === 'binary',
                  'text-sky-700 dark:text-sky-300': c.kind === 'bool',
                }"
                :title="cellTitle(rowAt(v.index)[j])"
                >{{ displayCell(rowAt(v.index)[j], c.kind) }}</span
              >
            </td>
            <td v-if="columns.length" aria-hidden="true" :class="FILLER_CELL" />
          </tr>
          <tr
            v-if="padBottom"
            aria-hidden="true"
            :style="{ height: `${padBottom}px` }"
          />
          <tr v-if="!displayRows.length">
            <td
              :colspan="columns.length + 1"
              class="px-3 py-2 text-xs text-muted-color"
            >
              No rows.
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>
