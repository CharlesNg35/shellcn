<script setup lang="ts">
import { computed, ref } from "vue";
import Button from "primevue/button";
import Menu from "primevue/menu";
import Select from "primevue/select";
import SelectButton from "primevue/selectbutton";
import type { MenuItem } from "primevue/menuitem";
import AppIcon from "@/components/AppIcon.vue";
import GraphSearch from "./GraphSearch.vue";
import type { GraphExportFormat } from "./useGraphExport";
import type { GraphLayoutMode, GraphNode, GraphView } from "./types";

const props = defineProps<{
  nodes: GraphNode[];
  shown: number;
  total: number;
  edgeCount: number;
  view: GraphView;
  layout: GraphLayoutMode;
  canExport: boolean;
  exporting: boolean;
  refreshing: boolean;
  busy: boolean;
}>();
const emit = defineEmits<{
  "update:view": [view: GraphView];
  "update:layout": [layout: GraphLayoutMode];
  relayout: [];
  export: [format: GraphExportFormat];
  refresh: [];
  focus: [id: string];
}>();

const exportMenu = ref<InstanceType<typeof Menu> | null>(null);
const exportItems: MenuItem[] = [
  { label: "PNG", command: () => emit("export", "png") },
  { label: "JPEG", command: () => emit("export", "jpeg") },
  { label: "SVG", command: () => emit("export", "svg") },
];
const viewOptions = [
  { value: "diagram", label: "Diagram", icon: "workflow" },
  { value: "list", label: "List", icon: "list" },
];
const layoutOptions = [
  { value: "grid", label: "Auto (packed)" },
  { value: "lr", label: "Left to right" },
  { value: "tb", label: "Top to bottom" },
  { value: "manual", label: "Manual (saved)" },
];

const countLabel = computed(() =>
  props.shown < props.total
    ? `${props.shown} of ${props.total} nodes`
    : `${props.total} ${props.total === 1 ? "node" : "nodes"}`,
);
</script>

<template>
  <div
    class="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-surface-200 px-3 py-2 dark:border-surface-800"
  >
    <div
      class="flex min-w-0 flex-[1_1_22rem] items-center gap-2 text-sm text-surface-500"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'workflow' }" :size="16" />
      <span
        class="shrink-0 whitespace-nowrap"
        role="status"
        data-test="graph-counts"
        >{{ countLabel }} · {{ edgeCount }}
        {{ edgeCount === 1 ? "edge" : "edges" }}</span
      >
      <GraphSearch :nodes="nodes" @select="emit('focus', $event)" />
    </div>
    <div class="flex shrink-0 items-center gap-1.5">
      <SelectButton
        :model-value="view"
        :options="viewOptions"
        option-label="label"
        option-value="value"
        :allow-empty="false"
        size="small"
        aria-label="Graph view"
        @update:model-value="emit('update:view', $event)"
      >
        <template #option="{ option }">
          <AppIcon
            :icon="{ type: 'lucide', value: option.icon }"
            :size="14"
            :title="option.label"
          />
          <span class="sr-only">{{ option.label }}</span>
        </template>
      </SelectButton>
      <template v-if="view === 'diagram'">
        <div class="w-36 shrink-0">
          <Select
            :model-value="layout"
            :options="layoutOptions"
            option-label="label"
            option-value="value"
            size="small"
            aria-label="Graph layout"
            @update:model-value="emit('update:layout', $event)"
          />
        </div>
        <Button
          type="button"
          severity="secondary"
          size="small"
          variant="text"
          aria-label="Re-run layout"
          title="Re-run layout (discards moved nodes)"
          @click="emit('relayout')"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'layout-grid' }"
            :size="14"
          />
        </Button>
        <Button
          type="button"
          severity="secondary"
          size="small"
          aria-label="Export graph"
          aria-haspopup="menu"
          :disabled="!canExport || exporting"
          @click="exportMenu?.toggle($event)"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'download' }"
            :size="14"
            :loading="exporting"
          />
          Export
          <AppIcon
            :icon="{ type: 'lucide', value: 'chevron-down' }"
            :size="14"
          />
        </Button>
        <Menu ref="exportMenu" :model="exportItems" popup />
      </template>
      <Button
        type="button"
        severity="secondary"
        size="small"
        variant="text"
        aria-label="Refresh graph"
        title="Refresh graph"
        :disabled="refreshing"
        @click="emit('refresh')"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: 'refresh-cw' }"
          :size="14"
          :loading="refreshing || busy"
        />
      </Button>
    </div>
  </div>
</template>
