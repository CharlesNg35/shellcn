<script setup lang="ts">
import { computed } from "vue";
import { SCOPE_SEPARATOR, useScopeStore } from "@/stores/scope";
import { useConnectionsStore } from "@/stores/connections";

// Names the header scope an action will run under (a cluster context, a
// namespace), so a confirmation never hides which target it acts on.
const props = defineProps<{ connectionId: string }>();
const scope = useScopeStore();
const connections = useConnectionsStore();

const entries = computed(() => {
  const protocol = connections.byId(props.connectionId)?.protocol;
  const filters = protocol
    ? (connections.projections[protocol]?.scope ?? [])
    : [];
  const values = scope.params(props.connectionId);
  return filters
    .filter((f) => values[f.param])
    .map((f) => ({
      label: f.label,
      value: values[f.param]!.split(SCOPE_SEPARATOR).join(", "),
    }));
});
</script>

<template>
  <p
    v-if="entries.length"
    class="flex flex-wrap gap-x-3 gap-y-1 text-xs text-surface-600 dark:text-surface-300"
    data-test="active-scope"
  >
    <span v-for="e in entries" :key="e.label">
      {{ e.label }}: <strong class="font-mono">{{ e.value }}</strong>
    </span>
  </p>
</template>
