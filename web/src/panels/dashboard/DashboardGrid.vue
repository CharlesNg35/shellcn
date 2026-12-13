<script setup lang="ts">
import { computed } from "vue";
import DashboardCellCard from "./DashboardCell.vue";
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
  }>(),
  {
    actions: () => [],
    resolveConfig: undefined,
    resolvePanel: undefined,
    variantData: null,
    resource: null,
    record: null,
    emptyText: "No panels.",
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

function onCardAction(action: Action, result?: Record<string, unknown>): void {
  emit("actionDone", action, result);
}
</script>

<template>
  <div class="@container h-full overflow-auto p-3">
    <div
      v-if="hasMetrics"
      class="mb-2 flex items-center justify-end gap-2"
      data-test="dashboard-range"
    >
      <span class="text-xs text-muted-color">History</span>
      <MetricsRangePicker v-model="metricsView.range.value" />
    </div>
    <div
      v-if="visibleCells.length"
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
  </div>
</template>
