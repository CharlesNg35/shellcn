<script setup lang="ts">
import type { PanelEmits } from "../core/types";
import { computed, ref, useId, watch } from "vue";
import { useElementSize, usePreferredReducedMotion } from "@vueuse/core";
import { VueDraggable } from "vue-draggable-plus";
import DashboardCellCard from "./DashboardCell.vue";
import DashboardToolbar from "./layout/DashboardToolbar.vue";
import DashboardCellArrange from "./layout/DashboardCellArrange.vue";
import DashboardResizeGrip from "./layout/DashboardResizeGrip.vue";
import { ROW_REM, type LayoutItem } from "./layout/dashboardLayout";
import { useDashboardLayout } from "./layout/useDashboardLayout";
import { useArrangeCommands } from "./layout/useArrangeCommands";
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

// A responsive grid of panel cards, each mounted lazily when it nears the
// viewport. The user may rearrange and resize the cards; the arrangement is
// kept per user on the connection under `layoutKey`. Shared by the
// connection-level `dashboard` layout and the `dashboard` panel type.
const props = withDefaults(
  defineProps<{
    connectionId: string;
    cells: DashboardCell[];
    layoutKey: string;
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

const emit = defineEmits<PanelEmits>();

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

const arrangement = useDashboardLayout(
  () => props.connectionId,
  () => props.layoutKey,
  () => props.cells,
);

interface Placed {
  cell: DashboardCell;
  item: LayoutItem;
}

const byKey = computed(() => new Map(props.cells.map((c) => [c.key, c])));

const placed = computed<Placed[]>({
  get: () =>
    arrangement.layout.value.flatMap((item) => {
      const cell = byKey.value.get(item.key);
      return cell && isVisible(cell.visibleWhen, props.variantData ?? {})
        ? [{ cell, item }]
        : [];
    }),
  set: (next) => arrangement.order(next.map((p) => p.cell.key)),
});

// Every metrics cell follows one time range and one crosshair, picked once.
const metricsView = provideSharedMetricsView();
const hasMetrics = computed(() =>
  placed.value.some((p) => cellPanel(p.cell) === "metrics"),
);

const arranging = ref(false);
watch(arranging, (on) => {
  if (!on) void arrangement.flush();
});
const grid = ref<HTMLElement | null>(null);
const container = ref<HTMLElement | null>(null);
const { width } = useElementSize(container);
// The grid goes to two columns at the @3xl container width (48rem).
const columns = computed(() => (width.value >= 48 * remPx() ? 2 : 1));
function remPx(): number {
  if (typeof document === "undefined") return 16;
  return parseFloat(getComputedStyle(document.documentElement).fontSize) || 16;
}

const motion = usePreferredReducedMotion();
const hintId = useId();

const commands = useArrangeCommands(
  arrangement,
  () => placed.value.map((p) => p.cell.key),
  (key) => byKey.value.get(key)?.label ?? key,
  grid,
);

function spanClass(item: LayoutItem): string {
  return item.span >= 2 ? "@3xl:col-span-2" : "";
}

function onDragEnd(event: { item?: HTMLElement }): void {
  commands.dropped(event.item?.dataset.cellKey);
}

function onCardAction(action: Action, result?: Record<string, unknown>): void {
  emit("actionDone", action, result);
}
</script>

<template>
  <div ref="container" class="@container h-full overflow-auto p-3">
    <DashboardToolbar
      v-if="placed.length > 1 || hasMetrics"
      v-model:arranging="arranging"
      :arrangeable="placed.length > 1"
      :customized="arrangement.customized.value"
      @reset="arrangement.reset()"
    >
      <div
        v-if="hasMetrics"
        class="mr-auto flex items-center gap-2 @3xl:mr-0"
        data-test="dashboard-range"
      >
        <span class="text-xs text-muted-color">History</span>
        <MetricsRangePicker v-model="metricsView.range.value" />
      </div>
    </DashboardToolbar>
    <p :id="hintId" class="sr-only">
      Arrow keys move this panel. Shift with the arrow keys resizes it. Enter
      opens more options.
    </p>
    <span class="sr-only" aria-live="polite" data-test="dashboard-announcer">{{
      commands.announcement.value
    }}</span>
    <div v-if="placed.length" ref="grid">
      <VueDraggable
        v-model="placed"
        :disabled="!arranging"
        handle="[data-drag-handle]"
        :animation="motion === 'reduce' ? 0 : 150"
        ghost-class="opacity-40"
        data-dashboard-grid
        class="grid grid-cols-1 items-start gap-3 @3xl:grid-cols-2"
        @end="onDragEnd"
      >
        <DashboardCellCard
          v-for="(p, index) in placed"
          :key="p.cell.key"
          :class="[
            spanClass(p.item),
            arranging
              ? 'outline-1 outline-offset-2 outline-primary-300 outline-dashed dark:outline-primary-700'
              : '',
          ]"
          :connection-id="props.connectionId"
          :cell="p.cell"
          :panel="cellPanel(p.cell)"
          :config="cellConfig(p.cell)"
          :resource="props.resource"
          :record="props.record"
          :actions="props.actions"
          :height-rem="p.item.rows ? p.item.rows * ROW_REM : undefined"
          @action-done="onCardAction"
          @select="(row) => emit('select', row)"
        >
          <template v-if="arranging" #controls>
            <DashboardCellArrange
              :cell-key="p.cell.key"
              :label="p.cell.label ?? p.cell.key"
              :index="index"
              :count="placed.length"
              :span="p.item.span"
              :rows="p.item.rows"
              :current-rows="() => commands.currentRows(p.cell.key)"
              :hint-id="hintId"
              @move="(target) => commands.move(p.cell.key, target)"
              @resize="(size) => commands.resize(p.cell.key, size)"
            />
          </template>
          <template v-if="arranging" #overlay>
            <DashboardResizeGrip
              :columns="columns"
              :span="p.item.span"
              @resize="(size) => arrangement.resize(p.cell.key, size)"
            />
          </template>
        </DashboardCellCard>
      </VueDraggable>
    </div>
    <div
      v-else
      class="flex h-full items-center justify-center text-sm text-muted-color"
    >
      {{ props.emptyText }}
    </div>
  </div>
</template>
