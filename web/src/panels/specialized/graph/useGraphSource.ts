import { computed, ref, shallowRef } from "vue";
import { fetchDoc } from "@/api/dataSource";
import type { GraphPanelConfig } from "@/types/projection";
import type { PanelProps } from "../../core/types";
import {
  INITIAL_NODE_LIMIT,
  MAX_GRAPH_NODES,
  mergeGraph,
  sliceGraph,
  type GraphSlice,
} from "./model";
import type { GraphEdge, GraphNode, GraphPayload } from "./types";

const EMPTY: GraphSlice = { nodes: [], edges: [], total: 0 };

export function normalizePayload(raw: unknown): GraphPayload {
  const doc = (raw ?? {}) as GraphPayload;
  const seen = new Set<string>();
  const nodes: GraphNode[] = [];
  for (const n of Array.isArray(doc.nodes) ? doc.nodes : []) {
    if (!n || typeof n.id !== "string" || !n.id || seen.has(n.id)) continue;
    seen.add(n.id);
    nodes.push(n);
  }
  const edges: GraphEdge[] = [];
  for (const e of Array.isArray(doc.edges) ? doc.edges : []) {
    if (!e || !seen.has(e.source) || !seen.has(e.target)) continue;
    edges.push(e);
  }
  return { nodes, edges };
}

export type SliceChange =
  | { kind: "load" }
  | { kind: "more" }
  | { kind: "expand"; anchor: string; added: string[] };

interface Options {
  // Runs in the same tick as the slice update, so positions are ready before
  // Vue renders the new nodes.
  onSlice: (change: SliceChange) => void;
  onExpandError: (message: string) => void;
  onExpandLimit: () => void;
}

export function useGraphSource(props: PanelProps, options: Options) {
  const payload = shallowRef<GraphPayload>({});
  const slice = shallowRef<GraphSlice>(EMPTY);
  const limit = ref(INITIAL_NODE_LIMIT);
  const loadedOnce = ref(false);
  const refreshing = ref(false);
  const expanding = ref(false);
  const error = ref<string | null>(null);
  let generation = 0;

  const config = computed(() => props.config as GraphPanelConfig | undefined);
  const capped = computed(() => slice.value.nodes.length < slice.value.total);

  async function load(): Promise<boolean> {
    if (!props.source) {
      loadedOnce.value = true;
      return false;
    }
    const gen = ++generation;
    refreshing.value = true;
    error.value = null;
    try {
      const next = normalizePayload(
        await fetchDoc<unknown>(props.connectionId, props.source, {
          resource: props.resource,
          record: props.record,
        }),
      );
      if (gen !== generation) return false;
      payload.value = next;
      slice.value = sliceGraph(next, limit.value);
      options.onSlice({ kind: "load" });
      loadedOnce.value = true;
      return true;
    } catch (e) {
      if (gen === generation) error.value = (e as Error).message;
      return false;
    } finally {
      if (gen === generation) refreshing.value = false;
    }
  }

  function reset(): void {
    generation += 1;
    payload.value = {};
    slice.value = EMPTY;
    limit.value = INITIAL_NODE_LIMIT;
    loadedOnce.value = false;
    refreshing.value = false;
    expanding.value = false;
    error.value = null;
  }

  function showMore(all = false): void {
    const total = payload.value.nodes?.length ?? 0;
    limit.value = Math.min(
      MAX_GRAPH_NODES,
      all ? total : limit.value + INITIAL_NODE_LIMIT,
    );
    slice.value = sliceGraph(payload.value, limit.value);
    options.onSlice({ kind: "more" });
  }

  async function expand(nodeId: string): Promise<void> {
    const routeId = config.value?.expandRouteId;
    if (!routeId || expanding.value) return;
    const gen = generation;
    expanding.value = true;
    try {
      const param = config.value?.expandParam || "node";
      const incoming = normalizePayload(
        await fetchDoc<unknown>(
          props.connectionId,
          { routeId, params: { ...props.source?.params, [param]: nodeId } },
          { resource: props.resource, record: props.record },
        ),
      );
      if (gen !== generation) return;
      const before = new Set(slice.value.nodes.map((n) => n.id));
      const full = mergeGraph(payload.value, incoming, Infinity);
      payload.value = { nodes: full.nodes, edges: full.edges };
      const shown = mergeGraph(slice.value, incoming);
      slice.value = {
        nodes: shown.nodes,
        edges: shown.edges,
        total: full.nodes.length,
      };
      options.onSlice({
        kind: "expand",
        anchor: nodeId,
        added: shown.nodes.filter((n) => !before.has(n.id)).map((n) => n.id),
      });
      limit.value = Math.max(limit.value, shown.nodes.length);
      if (shown.truncated) options.onExpandLimit();
    } catch (e) {
      if (gen === generation) options.onExpandError((e as Error).message);
    } finally {
      if (gen === generation) expanding.value = false;
    }
  }

  return {
    payload,
    slice,
    capped,
    loadedOnce,
    refreshing,
    expanding,
    error,
    config,
    load,
    reset,
    showMore,
    expand,
  };
}
