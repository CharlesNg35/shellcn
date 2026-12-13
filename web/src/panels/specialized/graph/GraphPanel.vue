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
import { useElementSize, useMediaQuery, watchDebounced } from "@vueuse/core";
import Button from "primevue/button";
import {
  Background,
  ControlButton,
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
import AppIcon from "@/components/AppIcon.vue";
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
import {
  fullyOnScreen,
  partlyOnScreen,
  type Box,
  type Screen,
} from "./navigation";
import { useGraphSource, type SliceChange } from "./useGraphSource";

const MAX_FILTER_CHIPS = 12;
const COMPACT_BELOW_ZOOM = 0.5;
// A first view never opens below this: a graph too large to fit legibly
// opens on its most connected node instead, with the minimap for the rest.
const READABLE_ZOOM = 0.75;
const MIN_ZOOM = 0.05;
const MAX_ZOOM = 2;
const ZOOM_FACTOR = 1.2;
const LAYOUT_MODES: GraphLayoutMode[] = ["grid", "lr", "tb", "manual"];

const props = defineProps<PanelProps>();
const notify = useNotify();

const flowId = `graph-${useId().replace(/[^a-zA-Z0-9_-]/g, "")}`;
const {
  getNode,
  getEdges,
  addSelectedNodes,
  removeSelectedNodes,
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
// Until the user pans or zooms, a resized panel refits the first view.
let userMoved = false;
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
  dismiss: closeDetails,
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
    "Arrow keys move between nodes, Enter opens a node's details, plus and minus zoom around the node, zero returns to the first view, Shift+zero fits the whole graph.",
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
  const next = viewFor(ids, MIN_ZOOM, maxZoom, padding);
  if (!next) return false;
  await setViewport(next, { duration: animate ? duration() : 0 });
  return true;
}

async function fitAll(animate = false): Promise<void> {
  pendingFit = !(await fitBounds(undefined, 1, "4%", animate));
  userMoved = false;
}

// Fits everything when that stays legible; otherwise frames the most
// connected node and its neighbours at a readable zoom.
async function fitInitial(animate = false): Promise<void> {
  await nextTick();
  userMoved = false;
  let next = viewFor(undefined, MIN_ZOOM, 1, "4%");
  if (next && next.zoom < READABLE_ZOOM) {
    const hub = hubNeighbourhood(slice.value.nodes, slice.value.edges);
    next = viewFor(hub, READABLE_ZOOM, 1, "8%");
  }
  pendingFit = !next;
  if (next) await setViewport(next, { duration: animate ? duration() : 0 });
}

function nodeBoxes(): Box[] {
  return slice.value.nodes.flatMap((node) => {
    const p = getNode(node.id)?.position ?? layout.positions.value.get(node.id);
    return p ? [{ id: node.id, x: p.x, y: p.y, ...nodeSize(node) }] : [];
  });
}

function screen(): Screen {
  const frame = graphFrame.value?.getBoundingClientRect();
  const minimap = graphFrame.value
    ?.querySelector(".vue-flow__minimap")
    ?.getBoundingClientRect();
  return {
    ...viewport.value,
    // Measured now: the details strip may have just taken height from it.
    width: frame?.width ?? frameWidth.value,
    height: frame?.height ?? frameHeight.value,
    occluded:
      frame && minimap
        ? [
            {
              left: minimap.left - frame.left,
              top: minimap.top - frame.top,
              right: minimap.right - frame.left,
              bottom: minimap.bottom - frame.top,
            },
          ]
        : [],
  };
}

async function reveal(box: Box): Promise<void> {
  if (fullyOnScreen(box, screen())) return;
  userMoved = true;
  await setCenter(box.x + box.width / 2, box.y + box.height / 2, {
    zoom: viewport.value.zoom,
    duration: duration(),
  });
}

// While the active node is off screen it is unmounted and holds no tab stop,
// so the frame takes it and passes focus on to the node.
const activeOnScreen = computed(() => {
  const id = keyboard.activeId.value;
  if (!id || !frameWidth.value) return true;
  const node = slice.value.nodes.find((n) => n.id === id);
  const p = layout.positions.value.get(id);
  if (!node || !p) return true;
  return partlyOnScreen({ id, ...p, ...nodeSize(node) }, screen());
});

function onFrameFocus(event: FocusEvent): void {
  if (event.target !== graphFrame.value || !keyboard.activeId.value) return;
  void keyboard.focus(keyboard.activeId.value);
}

function onMoveStart(event: { event: unknown }): void {
  if (event.event) userMoved = true;
}

function onMoveEnd(): void {
  keyboard.handOff(screen());
}

function closeDetails(): boolean {
  if (!selectedId.value) return false;
  const node = getNode(selectedId.value);
  if (node) removeSelectedNodes([node]);
  selectedId.value = null;
  return true;
}

// The details strip takes height from the canvas, which can push the node
// off screen and unmount it, so it is brought back into view.
async function openNode(id: string): Promise<void> {
  selectedId.value = id;
  const node = getNode(id);
  if (node) addSelectedNodes([node]);
  await nextTick();
  const box = nodeBoxes().find((b) => b.id === id);
  if (box) await reveal(box);
}

// Zooms about the focused node so it keeps its place on screen and stays
// mounted; without one, about the centre.
function zoomStep(step: ZoomStep, around: string | null): void {
  if (step === "fit") return void fitAll(true);
  if (step === "first") return void fitInitial(true);
  userMoved = true;
  const box = around ? nodeBoxes().find((b) => b.id === around) : undefined;
  if (!box) {
    if (step === "in") void zoomIn({ duration: duration() });
    else void zoomOut({ duration: duration() });
    return;
  }
  const { x, y, zoom } = viewport.value;
  const next = Math.min(
    MAX_ZOOM,
    Math.max(MIN_ZOOM, step === "in" ? zoom * ZOOM_FACTOR : zoom / ZOOM_FACTOR),
  );
  const cx = box.x + box.width / 2;
  const cy = box.y + box.height / 2;
  void setViewport(
    {
      x: cx * zoom + x - cx * next,
      y: cy * zoom + y - cy * next,
      zoom: next,
    },
    { duration: duration() },
  );
}

watch(selectedId, (id) => {
  if (!id) void nextTick(keyboard.restoreFocus);
});

watchDebounced(
  [panelWidth, panelHeight],
  () => {
    if (userMoved || pendingFit || view.value !== "diagram" || !hasNodes.value)
      return;
    void fitInitial();
  },
  { debounce: 150 },
);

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
  userMoved = true;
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
      class="graph-frame relative min-h-0 flex-1"
      :role="view === 'diagram' && hasNodes ? 'group' : undefined"
      :aria-label="view === 'diagram' && hasNodes ? 'Diagram' : undefined"
      :tabindex="
        view === 'diagram' && hasNodes && !activeOnScreen ? 0 : undefined
      "
      @keydown.capture="keyboard.onKeydown"
      @focus="onFrameFocus"
      @focusin="keyboard.onFocusIn"
      @focusout="keyboard.onFocusOut"
      @pointerdown="keyboard.onPointerDown"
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
        :min-zoom="MIN_ZOOM"
        :max-zoom="MAX_ZOOM"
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
        @move-start="onMoveStart"
        @move-end="onMoveEnd"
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
        <Controls :show-interactive="!compactCanvas">
          <!-- Vue Flow's own fit waits until every node has been measured,
               which never happens while off-screen nodes stay unmounted. -->
          <template #control-fit-view>
            <ControlButton label="Fit View" @click="fitAll(true)">
              <AppIcon
                :icon="{ type: 'lucide', value: 'maximize' }"
                :size="12"
              />
            </ControlButton>
          </template>
        </Controls>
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
      @close="closeDetails"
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
/* The canvas follows the app's .dark class, so light-dark() picks each pair
   without .dark overrides. */
.graph-canvas.vue-flow {
  color-scheme: light;
}
.dark .graph-canvas.vue-flow {
  color-scheme: dark;
}
.graph-canvas {
  --xy-background-color: light-dark(var(--p-surface-50), var(--p-surface-950));
  --xy-node-color: light-dark(var(--p-surface-800), var(--p-surface-100));
  --xy-node-background-color: light-dark(
    var(--p-surface-0),
    var(--p-surface-900)
  );
  --xy-minimap-background-color: light-dark(
    var(--p-surface-0),
    var(--p-surface-900)
  );
  --xy-minimap-mask-background-color: light-dark(
    rgb(15 23 42 / 0.12),
    rgb(0 0 0 / 0.55)
  );
  --xy-minimap-node-background-color: light-dark(
    var(--p-surface-500),
    var(--p-surface-700)
  );
  --xy-controls-button-color: light-dark(
    var(--p-surface-700),
    var(--p-surface-100)
  );
  --xy-controls-button-color-hover: light-dark(
    var(--p-surface-900),
    var(--p-surface-0)
  );
  --xy-controls-button-background-color: light-dark(
    var(--p-surface-0),
    var(--p-surface-800)
  );
  --xy-controls-button-background-color-hover: light-dark(
    var(--p-surface-100),
    var(--p-surface-700)
  );
  --xy-controls-button-border-color: light-dark(
    var(--p-surface-200),
    var(--p-surface-700)
  );
}
/* Outranks Vue Flow's own `.selectable:focus-visible { outline: none }`. */
.graph-canvas .vue-flow__node.vue-flow__node:focus-visible {
  outline: 2px solid var(--p-primary-color);
  outline-offset: 3px;
  border-radius: 8px;
}
.graph-frame:focus-visible {
  outline: 2px solid var(--p-primary-color);
  outline-offset: -2px;
}
.graph-canvas .vue-flow__minimap {
  border: 1px solid light-dark(var(--p-surface-300), var(--p-surface-700));
  border-radius: 6px;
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
