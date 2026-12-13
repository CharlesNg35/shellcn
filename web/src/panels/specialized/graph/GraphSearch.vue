<script setup lang="ts">
import { ref } from "vue";
import AutoComplete, {
  type AutoCompleteCompleteEvent,
  type AutoCompleteOptionSelectEvent,
} from "primevue/autocomplete";
import { nodeLabel } from "./model";
import type { GraphNode } from "./types";

const SUGGESTION_LIMIT = 50;

const props = defineProps<{ nodes: GraphNode[] }>();
const emit = defineEmits<{ select: [id: string] }>();

interface Option {
  id: string;
  label: string;
  group?: string;
}

const query = ref<string | Option>("");
const suggestions = ref<Option[]>([]);

function complete(event: AutoCompleteCompleteEvent): void {
  const needle = event.query.trim().toLowerCase();
  const out: Option[] = [];
  for (const n of props.nodes) {
    const label = nodeLabel(n);
    if (
      !needle ||
      label.toLowerCase().includes(needle) ||
      n.id.toLowerCase().includes(needle)
    ) {
      out.push({ id: n.id, label, group: n.group });
      if (out.length >= SUGGESTION_LIMIT) break;
    }
  }
  suggestions.value = out;
}

function select(event: AutoCompleteOptionSelectEvent): void {
  emit("select", (event.value as Option).id);
  query.value = "";
}
</script>

<template>
  <AutoComplete
    v-model="query"
    :suggestions="suggestions"
    option-label="label"
    placeholder="Find node…"
    aria-label="Find node"
    size="small"
    class="w-56 min-w-32 shrink"
    input-class="w-full"
    :delay="80"
    @complete="complete"
    @option-select="select"
  >
    <template #option="{ option }">
      <div class="flex min-w-0 items-center justify-between gap-3">
        <span class="truncate">{{ option.label }}</span>
        <span v-if="option.group" class="shrink-0 text-xs text-muted-color">{{
          option.group
        }}</span>
      </div>
    </template>
  </AutoComplete>
</template>
