import { computed, ref, type Ref } from "vue";
import { useStyleTag } from "@vueuse/core";
import type { Edge } from "@vue-flow/core";

function attr(value: string): string {
  return `"${value.replace(/["\\]/g, "\\$&").replace(/\n/g, "\\a ")}"`;
}

export function relatedOf(
  edges: Edge[],
  id: string,
  hidden: ReadonlySet<string>,
): { nodes: Set<string>; edges: string[] } {
  const nodes = new Set([id]);
  const ids: string[] = [];
  for (const e of edges) {
    if (hidden.has((e.data as { label?: string } | undefined)?.label ?? "")) {
      continue;
    }
    if (e.source === id || e.target === id) {
      nodes.add(e.source);
      nodes.add(e.target);
      ids.push(e.id);
    }
  }
  return { nodes, edges: ids };
}

// Dims everything except the focused node and its direct links through one
// generated stylesheet, so hovering never re-renders the graph.
export function useGraphHighlight(
  scope: string,
  edges: Ref<Edge[]>,
  hidden: Ref<ReadonlySet<string>>,
  selectedId: Ref<string | null>,
  paused: Ref<boolean>,
) {
  const hoveredId = ref<string | null>(null);
  const focusId = computed(() => hoveredId.value ?? selectedId.value);

  const css = computed(() => {
    const id = focusId.value;
    if (!id || paused.value) return "";
    const related = relatedOf(edges.value, id, hidden.value);
    const nodeSel = [...related.nodes].map((n) => `[data-id=${attr(n)}]`);
    const edgeSel = related.edges.map((e) => `[data-id=${attr(e)}]`);
    const root = `.${scope}`;
    const rules = [
      `${root} .vue-flow__node:not(${nodeSel.join(",")}) { opacity: 0.3; }`,
      edgeSel.length
        ? `${root} .vue-flow__edge:not(${edgeSel.join(",")}) { opacity: 0.12; }`
        : `${root} .vue-flow__edge { opacity: 0.12; }`,
    ];
    if (edgeSel.length) {
      rules.push(
        `${root} .vue-flow__edge:is(${edgeSel.join(",")}) .vue-flow__edge-path { stroke-width: 2.5; }`,
      );
    }
    return rules.join("\n");
  });

  useStyleTag(css);

  return { hoveredId, focusId };
}
