<script setup lang="ts">
import {
  computed,
  nextTick,
  provide,
  ref,
  shallowRef,
  useId,
  watch,
} from "vue";
import { useElementSize, useMediaQuery } from "@vueuse/core";
import Button from "primevue/button";
import {
  Background,
  Controls,
  MiniMap,
  VueFlow,
  getViewportForBounds,
  setupVueFlow,
  type Edge,
  type Node,
  type NodeChangeset,
  type NodeDragEvent,
  type NodeMouseEvent,
  type Padding,
  type Viewport,
} from "@xyflow/vue";
import "@xyflow/vue/style.css";
import { useNotify } from "@/composables/useNotify";
import { useTheme } from "@/composables/useTheme";
import { graphPositionsKey } from "@/stores/graphPositions";
import PanelLoader from "@/components/PanelLoader.vue";
import type { PanelProps } from "../../core/types";
import PanelError from "../../shared/PanelError.vue";
import { useConnectionInvalidationRefresh } from "../../shared/useConnectionInvalidationRefresh";
import GraphDetails from "./GraphDetails.vue";
import GraphEdgeFilter from "./GraphEdgeFilter.vue";
import GraphNodeList from "./GraphNodeList.vue";
import GraphToolbar from "./GraphToolbar.vue";
import RecordNode from "./RecordNode.vue";
import {
  GRAPH_COMPACT,
  INITIAL_NODE_LIMIT,
  MAX_GRAPH_NODES,
  hubNeighbourhood,
  nodeSize,
  toFlowEdges,
  type RecordNodeData,
  toFlowNodes,
} from "./model";
import { DEFAULT_ASPECT } from "./layout";
import type { LayoutResult } from "./layoutRunner";
import type { GraphLayoutMode, GraphView } from "./types";
import { useGraphExport, type GraphExportFormat } from "./useGraphExport";
import { useGraphHighlight } from "./useGraphHighlight";
import { useGraphKeyboard, type ZoomStep } from "./useGraphKeyboard";
import { useGraphLayout } from "./useGraphLayout";
import type { Box } from "./navigation";
import { useGraphSource, type SliceChange } from "./useGraphSource";

const MAX_FILTER_CHIPS = 12;
const COMPACT_BELOW_ZOOM = 0.5;
// A first view never opens below this: a graph too large to fit legibly
// opens on its most connected node instead, with the minimap for the rest.
const READABLE_ZOOM = 0.75;
const LAYOUT_MODES: GraphLayoutMode[] = ["grid", "lr", "tb", "manual"];

const props = defineProps<PanelProps>();
const notify = useNotify();

const flowId = `graph-${useId().replace(/[^a-zA-Z0-9_-]/g, "")}`;
const {
  getNode,
  getEdges,
  addSelectedNodes,
  updateEdge,
  setViewport,
  setCenter,
  updateNode,
  zoomIn,
  zoomOut,
  viewport,
  viewportInitialized,
} = setupVueFlow({ id: flowId });

const source = useGraphSource(props, {
  prepare: (next) => layout.prepare(next),
  onSlice,
  onExpandError: (message) => notify.error("Couldn't expand node", message),
  onExpandLimit: () =>
    notify.info(
      "Graph is at its display limit",
      "Refresh the graph to start over from the root.",
    ),
});
const { slice, config } = source;

const configuredLayout = computed<GraphLayoutMode>(() => {
  const value = config.value?.layout as GraphLayoutMode | undefined;
  return value && LAYOUT_MODES.includes(value) ? value : "grid";
});
const layout = useGraphLayout(
  slice,
  configuredLayout.value,
  () =>
    graphPositionsKey(
      props.connectionId,
      props.source?.routeId ?? "",
      props.resource?.uid ?? "",
    ),
  frameAspect,
);

const view = ref<GraphView>("diagram");
const selectedId = ref<string | null>(null);
const hidden = ref<ReadonlySet<string>>(new Set());
const graphFrame = ref<HTMLElement | null>(null);
const panelRoot = ref<HTMLElement | null>(null);
const reducedMotion = useMediaQuery("(prefers-reduced-motion: reduce)");
// Measured on the panel root, not the frame: the details bar is a sibling of
// the frame, so measuring the frame would tie compactness to selection.
const { width: panelWidth, height: panelHeight } = useElementSize(panelRoot);
const { width: frameWidth, height: frameHeight } = useElementSize(graphFrame);

// Packs components to the canvas shape so a fit fills the visible area.
function frameAspect(): number {
  if (!frameWidth.value || !frameHeight.value) return DEFAULT_ASPECT;
  return Math.min(3, Math.max(0.8, frameWidth.value / frameHeight.value));
}
const compactCanvas = computed(
  () =>
    panelWidth.value > 0 && (panelWidth.value < 420 || panelHeight.value < 320),
);
let pendingFit = true;
let loadedBefore = false;
// Filter toggles flip `hidden` on Vue Flow's own edges; rebuilding the edge
// list would re-render every edge.
let hiddenAtBuild: ReadonlySet<string> = hidden.value;

const flowNodes = computed(() =>
  toFlowNodes(
    slice.value.nodes,
    slice.value.edges,
    layout.positions.value,
    layout.vertical.value,
  ),
);
const flowEdges = computed(() =>
  toFlowEdges(slice.value.nodes, slice.value.edges, hiddenAtBuild),
);
// Vue Flow owns node and edge state (selection, drag, measured size) through
// v-model; a new slice or layout replaces it wholesale.
const nodes = shallowRef<Node<RecordNodeData>[]>([]);
const edges = shallowRef<Edge[]>([]);
const keyboard = useGraphKeyboard({
  frame: graphFrame,
  nodes,
  boxes: nodeBoxes,
  updateNode: (id, update) => updateNode(id, update),
  reveal,
  open: openNode,
  zoom: zoomStep,
});
watch(
  flowNodes,
  (next) => {
    const hub = hubNeighbourhood(slice.value.nodes, slice.value.edges)[0];
    nodes.value = keyboard.withTabStop(next, selectedId.value ?? hub);
  },
  { immediate: true },
);
watch(flowEdges, (next) => (edges.value = next), { immediate: true });
const highlight = useGraphHighlight(flowId, flowEdges, hidden, selectedId);
provide(
  GRAPH_COMPACT,
  computed(() => viewport.value.zoom < COMPACT_BELOW_ZOOM),
);

const ariaLabels = {
  "node.a11yDescription.default":
    "Arrow keys move between nodes, Enter opens a node's details, plus and minus zoom, zero fits the graph.",
};

const edgeLabels = computed(() => {
  const labels = new Set<string>();
  for (const edge of slice.value.edges) if (edge.label) labels.add(edge.label);
  return [...labels].sort();
});
const showFilter = computed(
  () =>
    view.value === "diagram" &&
    edgeLabels.value.length > 1 &&
    edgeLabels.value.length <= MAX_FILTER_CHIPS,
);
const visibleEdgeCount = computed(
  () =>
    slice.value.edges.filter((e) => !hidden.value.has(e.label ?? "")).length,
);
const selected = computed(
  () => slice.value.nodes.find((n) => n.id === selectedId.value) ?? null,
);
const canExpand = computed(() => Boolean(config.value?.expandRouteId));
const fitOnLoad = computed(() => config.value?.fitView ?? true);
const hasNodes = computed(() => slice.value.nodes.length > 0);
const remaining = computed(() => slice.value.total - slice.value.nodes.length);
const atCeiling = computed(() => slice.value.nodes.length >= MAX_GRAPH_NODES);
const nextStep = computed(() =>
  Math.min(
    INITIAL_NODE_LIMIT,
    remaining.value,
    MAX_GRAPH_NODES - slice.value.nodes.length,
  ),
);
const canShowAll = computed(() => slice.value.total <= MAX_GRAPH_NODES);

const { isDark } = useTheme();
const { exporting, exportGraph } = useGraphExport({
  input: () => ({
    nodes: slice.value.nodes,
    edges: slice.value.edges,
    positions: layout.positions.value,
    hidden: hidden.value,
    vertical: layout.vertical.value,
    dark: isDark.value,
  }),
  fileName,
  onSuccess: (name, note) =>
    notify.success("Graph exported", note ? `${name}. ${note}` : name),
  onError: (message) => notify.error("Graph export failed", message),
});

const canExport = computed(
  () =>
    (config.value?.exportable ?? true) &&
    !source.refreshing.value &&
    hasNodes.value,
);

function fileName(format: GraphExportFormat): string {
  const base =
    props.resource?.name ||
    props.resource?.uid ||
    props.source?.routeId ||
    "graph";
  const safe = base
    .toLowerCase()
    .replace(/[^a-z0-9._-]+/g, "-")
    .replace(/^-+|-+$/g, "");
  return `${safe || "graph"}.${format === "jpeg" ? "jpg" : format}`;
}

function onSlice(change: SliceChange, positions: LayoutResult | null): void {
  if (change.kind === "expand" || !positions) {
    if (change.kind === "expand")
      layout.placeAdded(change.anchor, change.added);
    return;
  }
  layout.apply(positions);
  if (change.kind === "more") {
    void fitAll(true);
    return;
  }
  if (fitOnLoad.value || !loadedBefore) void fitInitial();
  loadedBefore = true;
  if (selectedId.value && !selected.value) selectedId.value = null;
}

async function reload(): Promise<void> {
  await source.load();
}

function showMore(all: boolean): void {
  void source.showMore(all);
}

async function setLayout(mode: GraphLayoutMode): Promise<void> {
  if (await layout.setMode(mode)) void fitAll(true);
}

async function relayout(): Promise<void> {
  if (await layout.relayout()) void fitAll(true);
}

function setView(next: GraphView): void {
  view.value = next;
  if (next === "diagram") pendingFit = true;
}

function toggleLabel(label: string): void {
  const next = new Set(hidden.value);
  if (next.has(label)) next.delete(label);
  else next.add(label);
  hidden.value = next;
  hiddenAtBuild = next;
  for (const edge of getEdges.value) {
    const hide = next.has((edge.data as { label?: string })?.label ?? "");
    if (Boolean(edge.hidden) !== hide) updateEdge(edge.id, { hidden: hide });
  }
}

async function expandNode(id: string): Promise<void> {
  await source.expand(id);
}

function duration(): number {
  return reducedMotion.value ? 0 : 300;
}

function layoutBounds(ids?: string[]) {
  let minX = Infinity;
  let minY = Infinity;
  let maxX = -Infinity;
  let maxY = -Infinity;
  const wanted = ids ? new Set(ids) : null;
  for (const node of slice.value.nodes) {
    if (wanted && !wanted.has(node.id)) continue;
    const p = layout.positions.value.get(node.id);
    if (!p) continue;
    const size = nodeSize(node);
    minX = Math.min(minX, p.x);
    minY = Math.min(minY, p.y);
    maxX = Math.max(maxX, p.x + size.width);
    maxY = Math.max(maxY, p.y + size.height);
  }
  if (!Number.isFinite(minX)) return null;
  return { x: minX, y: minY, width: maxX - minX, height: maxY - minY };
}

// Fits from the computed layout rather than measured nodes: off-screen nodes
// are not mounted, so Vue Flow only knows the sizes of what is on screen.
function viewFor(
  ids: string[] | undefined,
  minZoom: number,
  maxZoom: number,
  padding: Padding,
): Viewport | null {
  const width = frameWidth.value;
  const height = frameHeight.value;
  const bounds = layoutBounds(ids);
  if (!viewportInitialized.value || !width || !height || !bounds) return null;
  return getViewportForBounds(bounds, width, height, minZoom, maxZoom, padding);
}

async function fitBounds(
  ids: string[] | undefined,
  maxZoom: number,
  padding: Padding,
  animate: boolean,
): Promise<boolean> {
  await nextTick();
  const next = viewFor(ids, 0.05, maxZoom, padding);
  if (!next) return false;
  await setViewport(next, { duration: animate ? duration() : 0 });
  return true;
}

async function fitAll(animate = false): Promise<void> {
  pendingFit = !(await fitBounds(undefined, 1, "4%", animate));
}

// Fits everything when that stays legible; otherwise frames the most
// connected node and its neighbours at a readable zoom.
async function fitInitial(): Promise<void> {
  await nextTick();
  let next = viewFor(undefined, 0.05, 1, "4%");
  if (next && next.zoom < READABLE_ZOOM) {
    const hub = hubNeighbourhood(slice.value.nodes, slice.value.edges);
    next = viewFor(hub, READABLE_ZOOM, 1, "8%");
  }
  pendingFit = !next;
  if (next) await setViewport(next, { duration: 0 });
}

function nodeBoxes(): Box[] {
  return slice.value.nodes.flatMap((node) => {
    const p = getNode(node.id)?.position ?? layout.positions.value.get(node.id);
    return p ? [{ id: node.id, x: p.x, y: p.y, ...nodeSize(node) }] : [];
  });
}

async function reveal(box: Box): Promise<void> {
  const { x, y, zoom } = viewport.value;
  const left = box.x * zoom + x;
  const top = box.y * zoom + y;
  const onScreen =
    left >= 0 &&
    top >= 0 &&
    left + box.width * zoom <= frameWidth.value &&
    top + box.height * zoom <= frameHeight.value;
  if (onScreen) return;
  await setCenter(box.x + box.width / 2, box.y + box.height / 2, {
    zoom,
    duration: duration(),
  });
}

function openNode(id: string): void {
  selectedId.value = id;
  const node = getNode(id);
  if (node) addSelectedNodes([node]);
}

function zoomStep(step: ZoomStep): void {
  if (step === "fit") void fitAll(true);
  else if (step === "in") void zoomIn({ duration: duration() });
  else void zoomOut({ duration: duration() });
}

function onPaneReady(): void {
  if (pendingFit) void fitInitial();
}

async function focusNode(id: string): Promise<void> {
  selectedId.value = id;
  keyboard.setActive(id);
  if (view.value !== "diagram") view.value = "diagram";
  for (let i = 0; i < 30 && !viewportInitialized.value; i++) {
    await new Promise((r) => requestAnimationFrame(r));
  }
  pendingFit = false;
  await fitBounds([id], 1.2, "19%", true);
  await nextTick();
  const node = getNode(id);
  if (node) addSelectedNodes([node]);
  const el = graphFrame.value?.querySelector<HTMLElement>(
    `.vue-flow__node[data-id="${CSS.escape(id)}"]`,
  );
  el?.focus({ preventScroll: true });
}

function locateNode(id: string): void {
  if (view.value === "list") selectedId.value = id;
  else void focusNode(id);
}

function onNodesChange(changes: NodeChangeset): void {
  for (const change of changes.getByType("select")) {
    if (change.selected) selectedId.value = change.id;
    else if (selectedId.value === change.id) selectedId.value = null;
  }
}

function onNodeClick(event: { node: { id: string } }): void {
  selectedId.value = event.node.id;
  keyboard.setActive(event.node.id);
}

function onDragStop(event: NodeDragEvent): void {
  layout.recordDrag(
    event.nodes.map((n) => ({ id: n.id, position: n.position })),
  );
}

function onNodeEnter(event: NodeMouseEvent): void {
  highlight.hoveredId.value = event.node.id;
}

function onNodeLeave(): void {
  highlight.hoveredId.value = null;
}

watch(
  () => [props.connectionId, props.resource?.uid, props.source?.routeId],
  () => {
    source.reset();
    selectedId.value = null;
    hidden.value = new Set();
    layout.restore();
    loadedBefore = false;
    pendingFit = true;
    void reload();
  },
  { immediate: true },
);

useConnectionInvalidationRefresh({
  connectionId: () => props.connectionId,
  refresh: reload,
});
</script>

<template>
  <div ref="panelRoot" class="flex h-full flex-col" :class="flowId">
    <GraphToolbar
      :nodes="slice.nodes"
      :shown="slice.nodes.length"
      :total="slice.total"
      :edge-count="visibleEdgeCount"
      :view="view"
      :layout="layout.mode.value"
      :can-export="canExport"
      :exporting="exporting"
      :refreshing="source.refreshing.value"
      :busy="source.expanding.value"
      @update:view="setView"
      @update:layout="setLayout"
      @relayout="relayout"
      @export="exportGraph"
      @refresh="reload"
      @focus="locateNode"
    />

    <div
      v-if="source.capped.value"
      class="flex shrink-0 flex-wrap items-center gap-x-3 gap-y-1 border-b border-surface-200 bg-surface-50 px-3 py-1.5 text-xs text-surface-600 dark:border-surface-800 dark:bg-surface-900 dark:text-surface-300"
      role="status"
      data-test="graph-cap"
    >
      <span
        >Showing {{ slice.nodes.length }} of {{ slice.total }} nodes, most
        connected first.</span
      >
      <span v-if="atCeiling" data-test="graph-ceiling"
        >Display limit of {{ MAX_GRAPH_NODES }} nodes reached. Search or use the
        list view to find the rest.</span
      >
      <Button v-else size="small" variant="link" @click="showMore(false)"
        >Show {{ nextStep }} more</Button
      >
      <Button
        v-if="canShowAll && !atCeiling"
        size="small"
        variant="link"
        @click="showMore(true)"
        >Show all {{ slice.total }}</Button
      >
    </div>

    <GraphEdgeFilter
      v-if="showFilter"
      :labels="edgeLabels"
      :hidden="hidden"
      @toggle="toggleLabel"
    />

    <div
      ref="graphFrame"
      class="relative min-h-0 flex-1"
      @keydown.capture="keyboard.onKeydown"
    >
      <div
        v-if="layout.computing.value"
        class="absolute inset-x-0 top-0 z-10 flex items-center gap-2 border-b border-surface-200 bg-surface-0/90 px-3 py-1.5 text-xs text-surface-600 dark:border-surface-800 dark:bg-surface-900/90 dark:text-surface-300"
        role="status"
        data-test="graph-laying-out"
      >
        <span
          class="h-1.5 w-1.5 animate-pulse rounded-full bg-primary-500 motion-reduce:animate-none"
          aria-hidden="true"
        />
        <span>Laying out the graph…</span>
      </div>
      <PanelLoader
        v-if="source.refreshing.value && !source.loadedOnce.value"
        label="Loading graph"
      />
      <PanelError
        v-else-if="source.error.value && !source.loadedOnce.value"
        :message="source.error.value"
        retryable
        @retry="reload"
      />
      <div
        v-else-if="!hasNodes"
        class="flex h-full items-center justify-center p-6 text-sm text-muted-color"
      >
        No graph data.
      </div>
      <GraphNodeList
        v-else-if="view === 'list'"
        :nodes="slice.nodes"
        :edges="slice.edges"
        :selected-id="selectedId"
        @select="selectedId = $event"
      />
      <VueFlow
        v-else
        v-model:nodes="nodes"
        v-model:edges="edges"
        :min-zoom="0.05"
        :max-zoom="2"
        :nodes-connectable="false"
        :edges-focusable="false"
        :edges-reconnectable="false"
        :delete-key-code="null"
        :force-color-mode="isDark ? 'dark' : 'light'"
        attribution-position="top-right"
        :aria-label-config="ariaLabels"
        only-render-visible-elements
        class="graph-canvas h-full bg-surface-50 dark:bg-surface-950"
        @node-click="onNodeClick"
        @node-double-click="expandNode($event.node.id)"
        @node-drag-stop="onDragStop"
        @node-mouse-enter="onNodeEnter"
        @node-mouse-leave="onNodeLeave"
        @nodes-change="onNodesChange"
        @init="onPaneReady"
      >
        <PanelError
          v-if="source.error.value"
          class="absolute top-3 right-3 left-3 z-10 shadow-lg"
          :message="source.error.value"
          retryable
          @retry="reload"
        />
        <template #node-record="recordProps">
          <RecordNode
            :id="recordProps.id"
            :data="recordProps.data"
            :selected="recordProps.selected"
          />
        </template>
        <Background :gap="16" />
        <Controls :show-interactive="!compactCanvas" />
        <MiniMap
          v-if="!compactCanvas"
          pannable
          zoomable
          mask-stroke-color="var(--p-primary-color)"
          :mask-stroke-width="2"
        />
      </VueFlow>
      <p
        v-if="canExpand && view === 'diagram' && hasNodes"
        class="pointer-events-none absolute bottom-2 left-1/2 -translate-x-1/2 rounded bg-surface-0/80 px-2 py-0.5 text-xs text-muted-color dark:bg-surface-900/80"
      >
        Double-click a node to expand it
      </p>
    </div>

    <GraphDetails
      v-if="selected"
      :node="selected"
      :nodes="slice.nodes"
      :edges="slice.edges"
      :can-expand="canExpand"
      :expanding="source.expanding.value"
      @focus="focusNode"
      @expand="expandNode"
      @close="selectedId = null"
    />
  </div>
</template>

<style>
.shellcn-graph-node {
  overflow: hidden;
  border-color: color-mix(in srgb, var(--p-primary-color) 55%, transparent);
  border-radius: 8px;
  font-size: 12px;
  white-space: nowrap;
  text-overflow: ellipsis;
}
.dark .graph-canvas .vue-flow__node-default {
  color: var(--p-surface-100);
  background: var(--p-surface-900);
}
/* Outranks Vue Flow's own `.selectable:focus-visible { outline: none }`. */
.graph-canvas .vue-flow__node.vue-flow__node:focus-visible {
  outline: 2px solid var(--p-primary-color);
  outline-offset: 3px;
  border-radius: 8px;
}
.graph-canvas .vue-flow__minimap {
  border: 1px solid var(--p-surface-300);
  border-radius: 6px;
}
.graph-canvas .vue-flow__minimap-node {
  fill: var(--p-surface-500);
}
.graph-canvas .vue-flow__minimap-mask {
  fill: rgb(15 23 42 / 0.12);
}
.dark .graph-canvas .vue-flow__minimap {
  border-color: var(--p-surface-700);
  background: var(--p-surface-900);
}
.dark .graph-canvas .vue-flow__minimap-mask {
  fill: rgb(0 0 0 / 0.55);
}
.dark .graph-canvas .vue-flow__minimap-node {
  fill: var(--p-surface-700);
}
.dark .graph-canvas .vue-flow__controls-button {
  color: var(--p-surface-100);
  fill: var(--p-surface-100);
  background: var(--p-surface-800);
  border-bottom-color: var(--p-surface-700);
}
.dark .graph-canvas .vue-flow__controls-button:hover {
  background: var(--p-surface-700);
}
.graph-canvas .vue-flow__attribution {
  --xy-attribution-background-color: transparent;
}
.graph-canvas .vue-flow__attribution a {
  color: var(--p-text-muted-color);
}
@media (prefers-reduced-motion: no-preference) {
  .graph-canvas .vue-flow__node,
  .graph-canvas .vue-flow__edge {
    transition: opacity 0.15s ease;
  }
}
</style>
