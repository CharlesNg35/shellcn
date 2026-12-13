<script setup lang="ts">
import { computed, markRaw, ref, watch } from "vue";
import Button from "primevue/button";
import DataTable from "primevue/datatable";
import Column from "primevue/column";
import InputText from "primevue/inputtext";
import { fetchDoc } from "@/api/dataSource";
import type { TracePanelConfig } from "@/types/projection";
import type { PanelProps } from "../core/types";
import PanelError from "../shared/PanelError.vue";
import SkeletonList from "@/components/SkeletonList.vue";
import AppIcon from "@/components/AppIcon.vue";
import { useRefreshableSource } from "../shared/useRefreshableSource";
import TraceSpanDetail from "./trace/TraceSpanDetail.vue";
import { formatSpanMs } from "./trace/traceFormat";
import {
  buildTraceTree,
  filterRows,
  isErrorSpan,
  serviceColor,
  visibleTreeRows,
  type SpanRow,
  type TracePayload,
} from "./trace/traceTree";

const props = defineProps<PanelProps>();

// A distributed trace has no natural bound, so the panel renders a prefix of the
// waterfall and says how much it dropped.
const MAX_SPANS = 2000;
const VIRTUAL_THRESHOLD = 100;
// Two stacked lines (text-sm 20px + text-xs 16px) inside the preset `bodyCell`
// (py-2 = 16px) plus its 1px bottom border.
const ROW_HEIGHT = 53;
const MAX_INDENT_DEPTH = 24;
const INDENT_PX = 14;
const MAX_LEGEND = 10;

const filterText = ref("");
const selectedKey = ref<string | null>(null);
const collapsed = ref<Set<string>>(new Set());
const traceConfig = computed(
  () => props.config as TracePanelConfig | undefined,
);

async function loadTrace(): Promise<TracePayload> {
  if (!props.source) return {};
  const doc = await fetchDoc<TracePayload>(props.connectionId, props.source, {
    resource: props.resource,
    record: props.record,
  });
  return markRaw(doc ?? {});
}

const {
  data: payload,
  refreshing,
  error,
  showInitialLoader,
  blockingError,
  load,
  reset,
} = useRefreshableSource<TracePayload>(loadTrace, {
  initialValue: () => ({}),
  connectionId: () => props.connectionId,
});

const tree = computed(() =>
  buildTraceTree(Array.isArray(payload.value.spans) ? payload.value.spans : []),
);
const totalSpans = computed(() => tree.value.rows.length);
const traceDuration = computed(() => tree.value.end - tree.value.start);

function spanService(row: SpanRow): string {
  const field = traceConfig.value?.serviceField;
  const value = field ? row.span[field] : row.span.service;
  return String(value ?? row.span.service ?? "unknown");
}

const services = computed(() => {
  const seen = new Set<string>();
  for (const row of tree.value.rows) {
    seen.add(spanService(row));
    if (seen.size > MAX_LEGEND) break;
  }
  return [...seen];
});

const filtering = computed(() => filterText.value.trim().length > 0);
const filteredRows = computed(() =>
  filtering.value
    ? filterRows(tree.value.rows, filterText.value, spanService)
    : visibleTreeRows(tree.value.rows, collapsed.value),
);
const truncated = computed(() => filteredRows.value.length > MAX_SPANS);
const visibleRows = computed(() =>
  truncated.value ? filteredRows.value.slice(0, MAX_SPANS) : filteredRows.value,
);
const rowVirtualScroller = computed(() =>
  visibleRows.value.length > VIRTUAL_THRESHOLD
    ? { itemSize: ROW_HEIGHT }
    : undefined,
);

const selected = computed<SpanRow | null>(() => {
  const key = selectedKey.value;
  if (key == null) return null;
  return tree.value.rows.find((row) => row.key === key) ?? null;
});

function indent(row: SpanRow): string {
  return `${Math.min(row.depth, MAX_INDENT_DEPTH) * INDENT_PX}px`;
}

function barColor(row: SpanRow): string {
  return isErrorSpan(row.span) ? "#f43f5e" : serviceColor(spanService(row));
}

function toggleCollapse(row: SpanRow): void {
  const next = new Set(collapsed.value);
  if (next.has(row.key)) next.delete(row.key);
  else next.add(row.key);
  collapsed.value = next;
}

function collapseAll(): void {
  collapsed.value = new Set(
    tree.value.rows.filter((row) => row.childCount).map((row) => row.key),
  );
}

function expandAll(): void {
  collapsed.value = new Set();
}

async function refreshTrace(): Promise<void> {
  const next = await load();
  if (next) {
    selectedKey.value = null;
    collapsed.value = new Set();
  }
}

function selectRow(event: { data: unknown }): void {
  const row = event.data as SpanRow;
  selectedKey.value = selectedKey.value === row.key ? null : row.key;
}

watch(
  () => [
    props.connectionId,
    props.resource?.uid,
    props.source?.routeId,
    JSON.stringify(props.source?.params ?? {}),
    JSON.stringify(props.record ?? {}),
  ],
  () => {
    selectedKey.value = null;
    collapsed.value = new Set();
    reset();
    void refreshTrace();
  },
  {
    immediate: true,
  },
);
</script>

<template>
  <div class="flex h-full flex-col">
    <div
      class="flex flex-wrap items-center gap-3 border-b border-surface-200 px-3 py-2 dark:border-surface-800"
    >
      <InputText
        v-model="filterText"
        placeholder="Filter spans"
        aria-label="Filter spans"
        class="w-56"
      />
      <span class="text-xs text-muted-color" data-test="trace-count">
        {{ totalSpans }} spans
        <template v-if="totalSpans">
          · {{ formatSpanMs(traceDuration) }}</template
        >
      </span>
      <span
        v-if="truncated"
        data-test="trace-truncated"
        class="text-xs text-amber-600 dark:text-amber-400"
        role="status"
      >
        Showing {{ MAX_SPANS }} of {{ filteredRows.length }} spans. Filter or
        collapse to narrow the trace.
      </span>
      <div class="ml-auto flex items-center gap-1">
        <Button
          type="button"
          severity="secondary"
          variant="text"
          size="small"
          :disabled="filtering || !totalSpans"
          @click="expandAll"
        >
          Expand all
        </Button>
        <Button
          type="button"
          severity="secondary"
          variant="text"
          size="small"
          :disabled="filtering || !totalSpans"
          @click="collapseAll"
        >
          Collapse all
        </Button>
        <Button
          type="button"
          severity="secondary"
          :disabled="refreshing"
          @click="refreshTrace"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'refresh-cw' }"
            :size="14"
            :loading="refreshing"
          />
          Refresh
        </Button>
      </div>
    </div>

    <ul
      v-if="services.length > 1"
      class="flex shrink-0 flex-wrap items-center gap-3 border-b border-surface-200 px-3 py-1.5 text-xs text-muted-color dark:border-surface-800"
      aria-label="Services"
      data-test="trace-legend"
    >
      <li
        v-for="service in services.slice(0, MAX_LEGEND)"
        :key="service"
        class="flex items-center gap-1.5"
      >
        <span
          class="h-2 w-2 rounded-full"
          :style="{ backgroundColor: serviceColor(service) }"
        />
        {{ service }}
      </li>
      <li v-if="services.length > MAX_LEGEND">and more</li>
    </ul>

    <div
      class="grid min-h-0 flex-1"
      :class="
        selected ? 'grid-cols-[minmax(0,1fr)_minmax(0,20rem)]' : 'grid-cols-1'
      "
    >
      <div class="min-h-0 overflow-hidden">
        <SkeletonList v-if="showInitialLoader" />
        <PanelError
          v-else-if="blockingError"
          :message="blockingError"
          retryable
          @retry="refreshTrace"
        />
        <DataTable
          v-else
          :value="visibleRows"
          data-key="key"
          scrollable
          scroll-height="flex"
          selection-mode="single"
          :virtual-scroller-options="rowVirtualScroller"
          @row-click="selectRow"
        >
          <template v-if="error" #header>
            <PanelError :message="error" retryable @retry="refreshTrace" />
          </template>
          <template #empty>
            {{ filtering ? "No spans match the filter." : "No spans." }}
          </template>
          <Column header="Span">
            <template #body="{ data }">
              <div
                class="flex min-w-0 items-center gap-1"
                :style="{ paddingLeft: indent(data as SpanRow) }"
              >
                <Button
                  v-if="(data as SpanRow).childCount && !filtering"
                  type="button"
                  severity="secondary"
                  variant="text"
                  size="small"
                  class="shrink-0 !p-0.5"
                  :aria-label="`${collapsed.has((data as SpanRow).key) ? 'Expand' : 'Collapse'} ${(data as SpanRow).span.name}`"
                  :aria-expanded="!collapsed.has((data as SpanRow).key)"
                  @click.stop="toggleCollapse(data as SpanRow)"
                >
                  <AppIcon
                    :icon="{
                      type: 'lucide',
                      value: collapsed.has((data as SpanRow).key)
                        ? 'chevron-right'
                        : 'chevron-down',
                    }"
                    :size="12"
                  />
                </Button>
                <span v-else class="w-4 shrink-0" />
                <div class="min-w-0">
                  <div class="truncate text-sm">
                    {{ (data as SpanRow).span.name }}
                  </div>
                  <div class="truncate text-xs text-muted-color">
                    {{ spanService(data as SpanRow) }}
                    <template
                      v-if="collapsed.has((data as SpanRow).key) && !filtering"
                    >
                      · {{ (data as SpanRow).childCount }} hidden
                    </template>
                  </div>
                </div>
              </div>
            </template>
          </Column>
          <Column header="Duration" style="width: 7rem">
            <template #body="{ data }">
              {{ formatSpanMs((data as SpanRow).duration) }}
            </template>
          </Column>
          <Column header="Timeline" style="width: 45%">
            <template #body="{ data }">
              <div
                class="relative h-6 rounded bg-surface-100 dark:bg-surface-800"
              >
                <div
                  class="absolute top-1 h-4 rounded"
                  :data-error="isErrorSpan((data as SpanRow).span) || undefined"
                  :style="{
                    left: `${(data as SpanRow).offset}%`,
                    width: `${(data as SpanRow).width}%`,
                    backgroundColor: barColor(data as SpanRow),
                  }"
                />
              </div>
            </template>
          </Column>
        </DataTable>
      </div>

      <TraceSpanDetail
        v-if="selected"
        :row="selected"
        :service="spanService(selected)"
        :trace-start="tree.start"
        @close="selectedKey = null"
      />
    </div>
  </div>
</template>
