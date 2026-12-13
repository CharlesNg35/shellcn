<script setup lang="ts">
import { computed, ref } from "vue";
import Button from "primevue/button";
import DashboardCellCard from "./DashboardCell.vue";
import { CONTENT_SIZED } from "./contentSized";
import { LAYOUT_COLUMNS, type LayoutItem } from "./dashboardLayout";
import { useDashboardLayout } from "./useDashboardLayout";
import { useGridStack } from "./useGridStack";
import MetricsRangePicker from "../streaming/metrics/MetricsRangePicker.vue";
import { provideSharedMetricsView } from "../streaming/metrics/metricsRange";
import { resolvedPanelConfig, resolvedPanelType } from "../core/variants";
import { isVisible } from "../form/condition";
import type {
  Action,
  DashboardCell,
  PanelType,
  ResourceIdentity,
  Row,
} from "@/types/projection";

// Presentational, layout-only: a responsive grid of panel cards, each mounted
// lazily when it nears the viewport.
// Shared by the connection-level `dashboard` layout and the `dashboard` panel
// type so the grid lives in exactly one place.
const props = withDefaults(
  defineProps<{
    connectionId: string;
    cells: DashboardCell[];
    actions?: Action[];
    // Optional config resolver for connection-level dashboard tabs; defaults to
    // the cell's own manifest config.
    resolveConfig?: (cell: DashboardCell) => Record<string, unknown>;
    resolvePanel?: (cell: DashboardCell) => PanelType;
    variantData?: Record<string, unknown> | null;
    resource?: ResourceIdentity | null;
    record?: Row | null;
    emptyText?: string;
    // Identifies the dashboard for a per-user arrangement; without one the
    // cards keep the manifest's order and spans.
    layoutId?: string | null;
  }>(),
  {
    actions: () => [],
    resolveConfig: undefined,
    resolvePanel: undefined,
    variantData: null,
    resource: null,
    record: null,
    emptyText: "No panels.",
    layoutId: null,
  },
);

const emit = defineEmits<{
  actionDone: [action: Action, result?: Record<string, unknown>];
  select: [row: Row];
}>();

function spanClass(cell: DashboardCell): string {
  return (cell.span ?? 1) >= 2 ? "@3xl:col-span-2" : "";
}

function cellConfig(cell: DashboardCell): Record<string, unknown> {
  return props.resolveConfig
    ? props.resolveConfig(cell)
    : resolvedPanelConfig(cell, props.variantData ?? {});
}

function cellPanel(cell: DashboardCell): PanelType {
  return props.resolvePanel
    ? props.resolvePanel(cell)
    : resolvedPanelType(cell, props.variantData ?? {});
}

const visibleCells = computed(() =>
  props.cells.filter((cell) =>
    isVisible(cell.visibleWhen, props.variantData ?? {}),
  ),
);

// Every metrics cell follows one time range and one crosshair, picked once.
const metricsView = provideSharedMetricsView();
const hasMetrics = computed(() =>
  visibleCells.value.some((cell) => cellPanel(cell) === "metrics"),
);

const arrangeable = computed(() => Boolean(props.layoutId));
const {
  layout,
  customized,
  save: saveLayout,
  reset: resetLayout,
} = useDashboardLayout(
  computed(() => props.layoutId ?? null),
  visibleCells,
);
const position = computed(
  () => new Map(layout.value.map((item) => [item.key, item])),
);
const gridEl = ref<HTMLElement | null>(null);
const announcement = ref("");
const grid = useGridStack({
  container: gridEl,
  layout,
  keys: () => visibleCells.value.map((cell) => cell.key),
  onChange: (items: LayoutItem[]) => saveLayout(items),
});

function contentSized(cell: DashboardCell): boolean {
  return CONTENT_SIZED.has(cellPanel(cell));
}

const STEPS: Record<string, [number, number]> = {
  ArrowLeft: [-1, 0],
  ArrowRight: [1, 0],
  ArrowUp: [0, -1],
  ArrowDown: [0, 1],
};

function onArrange(cell: DashboardCell, event: KeyboardEvent): void {
  const step = STEPS[event.key];
  if (!step || event.altKey || event.ctrlKey || event.metaKey) return;
  event.preventDefault();
  const [dx, dy] = step;
  const name = cell.label ?? cell.key;
  const changed = event.shiftKey
    ? grid.resize(cell.key, dx, dy * 2)
    : grid.move(cell.key, dx, dy);
  const item = position.value.get(cell.key);
  if (!changed || !item) {
    announcement.value = `${name} cannot go further that way.`;
    return;
  }
  announcement.value = event.shiftKey
    ? `${name} is ${item.w} of ${LAYOUT_COLUMNS} columns wide.`
    : `${name} moved to column ${item.x + 1}, row ${item.y + 1}.`;
}

function onReset(): void {
  resetLayout();
  announcement.value = "Layout reset.";
}

function onCardAction(action: Action, result?: Record<string, unknown>): void {
  emit("actionDone", action, result);
}
</script>

<template>
  <div class="@container h-full overflow-auto p-3">
    <div
      v-if="hasMetrics || (arrangeable && customized)"
      class="mb-2 flex items-center justify-end gap-2"
      data-test="dashboard-range"
    >
      <Button
        v-if="arrangeable && customized"
        type="button"
        size="small"
        severity="secondary"
        text
        label="Reset layout"
        data-test="dashboard-reset-layout"
        @click="onReset"
      />
      <template v-if="hasMetrics">
        <span class="text-xs text-muted-color">History</span>
        <MetricsRangePicker v-model="metricsView.range.value" />
      </template>
    </div>
    <div
      v-if="visibleCells.length && arrangeable"
      ref="gridEl"
      class="grid-stack -m-1.5"
      :class="{ invisible: !grid.ready.value }"
      data-test="dashboard-layout"
    >
      <div
        v-for="cell in visibleCells"
        :key="cell.key"
        class="grid-stack-item"
        :gs-id="cell.key"
        :gs-x="position.get(cell.key)?.x"
        :gs-y="position.get(cell.key)?.y"
        :gs-w="position.get(cell.key)?.w"
        :gs-h="position.get(cell.key)?.h"
        :gs-size-to-content="contentSized(cell) || undefined"
        data-test="dashboard-layout-item"
      >
        <div class="grid-stack-item-content">
          <DashboardCellCard
            :connection-id="props.connectionId"
            :cell="cell"
            :panel="cellPanel(cell)"
            :config="cellConfig(cell)"
            :resource="props.resource"
            :record="props.record"
            :actions="props.actions"
            fill
            :movable="grid.editable.value"
            @action-done="onCardAction"
            @select="(row) => emit('select', row)"
            @arrange="(event) => onArrange(cell, event)"
          />
        </div>
      </div>
    </div>
    <div
      v-else-if="visibleCells.length"
      class="grid grid-cols-1 items-start gap-3 @3xl:grid-cols-2"
    >
      <DashboardCellCard
        v-for="cell in visibleCells"
        :key="cell.key"
        :class="spanClass(cell)"
        :connection-id="props.connectionId"
        :cell="cell"
        :panel="cellPanel(cell)"
        :config="cellConfig(cell)"
        :resource="props.resource"
        :record="props.record"
        :actions="props.actions"
        @action-done="onCardAction"
        @select="(row) => emit('select', row)"
      />
    </div>
    <div
      v-else
      class="flex h-full items-center justify-center text-sm text-muted-color"
    >
      {{ props.emptyText }}
    </div>
    <div class="sr-only" aria-live="polite" data-test="dashboard-announce">
      {{ announcement }}
    </div>
  </div>
</template>

<style scoped>
.grid-stack :deep(.grid-stack-placeholder > .placeholder-content) {
  border: 2px dashed var(--p-primary-500);
  border-radius: 0.5rem;
  background: transparent;
  opacity: 0.6;
}
</style>
