<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import AppIcon from "@/components/AppIcon.vue";
import { nodeLabel } from "./model";
import type { GraphEdge, GraphNode } from "./types";

const MAX_RELATIONS = 40;

const props = defineProps<{
  node: GraphNode;
  nodes: GraphNode[];
  edges: GraphEdge[];
  canExpand: boolean;
  expanding: boolean;
}>();
const emit = defineEmits<{
  focus: [id: string];
  expand: [id: string];
  close: [];
}>();

const properties = computed(() =>
  Object.entries(props.node.properties ?? {}).map(([key, value]) => ({
    key,
    value:
      value !== null && typeof value === "object"
        ? JSON.stringify(value)
        : String(value),
  })),
);

const relations = computed(() => {
  const labels = new Map(props.nodes.map((n) => [n.id, nodeLabel(n)]));
  const out: Array<{
    key: string;
    outgoing: boolean;
    other: string;
    otherLabel: string;
    via: string;
  }> = [];
  props.edges.forEach((e, i) => {
    if (e.source !== props.node.id && e.target !== props.node.id) return;
    const outgoing = e.source === props.node.id;
    const other = outgoing ? e.target : e.source;
    const single = e.sourceField && e.targetField && e.label === e.sourceField;
    const fields = single ? `${e.sourceField} → ${e.targetField}` : "";
    out.push({
      key: `${i}`,
      outgoing,
      other,
      otherLabel: labels.get(other) ?? other,
      via: fields || e.label || "",
    });
  });
  return out;
});
const shownRelations = computed(() => relations.value.slice(0, MAX_RELATIONS));
</script>

<template>
  <section
    class="@container max-h-48 shrink-0 overflow-auto border-t border-surface-200 p-3 text-sm dark:border-surface-800"
    aria-label="Node details"
    @keydown.esc.stop="emit('close')"
  >
    <div class="flex items-start justify-between gap-2">
      <div class="min-w-0">
        <p class="truncate font-semibold text-surface-900 dark:text-surface-0">
          {{ nodeLabel(node) }}
        </p>
        <p v-if="node.summary" class="mt-0.5 text-muted-color">
          {{ node.summary }}
        </p>
      </div>
      <div class="flex shrink-0 items-center gap-1">
        <Button
          size="small"
          severity="secondary"
          variant="text"
          aria-label="Show in diagram"
          title="Show in diagram"
          @click="emit('focus', node.id)"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'locate-fixed' }"
            :size="14"
          />
        </Button>
        <Button
          v-if="canExpand"
          size="small"
          severity="secondary"
          variant="text"
          :disabled="expanding"
          @click="emit('expand', node.id)"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'git-branch-plus' }"
            :size="14"
            :loading="expanding"
          />
          Expand
        </Button>
        <Button
          size="small"
          severity="secondary"
          variant="text"
          aria-label="Close details"
          @click="emit('close')"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'x' }" :size="14" />
        </Button>
      </div>
    </div>
    <dl
      v-if="properties.length"
      class="mt-2 grid grid-cols-[minmax(min-content,max-content)_minmax(0,1fr)] gap-x-4 gap-y-1 @max-sm:grid-cols-1"
    >
      <template v-for="p in properties" :key="p.key">
        <dt class="text-muted-color">{{ p.key }}</dt>
        <dd class="min-w-0 break-words text-surface-700 dark:text-surface-300">
          {{ p.value }}
        </dd>
      </template>
    </dl>
    <div v-if="relations.length" class="mt-2">
      <p class="text-xs font-medium text-muted-color">
        {{ relations.length }}
        {{ relations.length === 1 ? "relation" : "relations" }}
      </p>
      <ul class="mt-1 flex flex-wrap gap-1">
        <li v-for="r in shownRelations" :key="r.key">
          <Button
            size="small"
            severity="secondary"
            variant="outlined"
            :title="r.via"
            @click="emit('focus', r.other)"
          >
            <AppIcon
              :icon="{
                type: 'lucide',
                value: r.outgoing ? 'arrow-right' : 'arrow-left',
              }"
              :size="12"
            />
            {{ r.otherLabel }}
            <span v-if="r.via" class="text-muted-color">· {{ r.via }}</span>
          </Button>
        </li>
      </ul>
    </div>
  </section>
</template>
