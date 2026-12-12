<script setup lang="ts">
import { computed } from "vue";
import DataTable, { type DataTableRowSelectEvent } from "primevue/datatable";
import Column from "primevue/column";
import { nodeLabel } from "./model";
import type { GraphEdge, GraphNode } from "./types";

const VIRTUAL_THRESHOLD = 100;
const ROW_HEIGHT = 37;

const props = defineProps<{
  nodes: GraphNode[];
  edges: GraphEdge[];
  selectedId: string | null;
}>();
const emit = defineEmits<{ select: [id: string] }>();

interface Row {
  id: string;
  label: string;
  group: string;
  fields: number;
  links: number;
}

const rows = computed<Row[]>(() => {
  const links = new Map<string, number>();
  for (const e of props.edges) {
    links.set(e.source, (links.get(e.source) ?? 0) + 1);
    if (e.target !== e.source) {
      links.set(e.target, (links.get(e.target) ?? 0) + 1);
    }
  }
  return props.nodes.map((n) => ({
    id: n.id,
    label: nodeLabel(n),
    group: n.group ?? "",
    fields: n.fields?.length ?? 0,
    links: links.get(n.id) ?? 0,
  }));
});

const hasFields = computed(() => rows.value.some((r) => r.fields > 0));
const selection = computed(
  () => rows.value.find((r) => r.id === props.selectedId) ?? null,
);
const virtual = computed(() =>
  rows.value.length > VIRTUAL_THRESHOLD ? { itemSize: ROW_HEIGHT } : undefined,
);

function onSelect(event: DataTableRowSelectEvent): void {
  emit("select", (event.data as Row).id);
}
</script>

<template>
  <DataTable
    :value="rows"
    :selection="selection"
    data-key="id"
    selection-mode="single"
    :meta-key-selection="false"
    scrollable
    scroll-height="flex"
    sort-field="label"
    :sort-order="1"
    removable-sort
    size="small"
    :virtual-scroller-options="virtual"
    class="h-full"
    aria-label="Graph nodes"
    @row-select="onSelect"
  >
    <template #empty>No nodes.</template>
    <Column field="label" header="Name" sortable />
    <Column field="group" header="Group" sortable />
    <Column v-if="hasFields" field="fields" header="Fields" sortable />
    <Column field="links" header="Links" sortable />
  </DataTable>
</template>
