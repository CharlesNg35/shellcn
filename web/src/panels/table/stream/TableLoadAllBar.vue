<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import ProgressBar from "primevue/progressbar";
import { BOTTOM_DOCK_ATTR } from "@/composables/useDockedBand";
import { gridFooterClass } from "@/primevue/preset";
import type { LoadAllPhase } from "./useLoadAll";

const props = defineProps<{
  phase: LoadAllPhase;
  loaded: number;
  total?: number;
  error?: string | null;
  // What the rows are called, plural.
  noun?: string;
}>();
const emit = defineEmits<{ stop: []; reload: []; pages: [] }>();

const n = (v: number) => v.toLocaleString();
const of = computed(() =>
  props.total === undefined ? "" : ` of ${n(props.total)}`,
);
const status = computed(() => {
  const rows = props.noun ?? "rows";
  switch (props.phase) {
    case "loading":
      return `Loading ${rows}… ${n(props.loaded)}${of.value}`;
    case "done":
      return `All ${n(props.loaded)} ${rows}`;
    case "capped":
      return `First ${n(props.loaded)}${of.value} ${rows}, the most a table holds`;
    case "stopped":
      return `${n(props.loaded)}${of.value} ${rows}, stopped`;
    case "error":
      return `${n(props.loaded)}${of.value} ${rows}, then: ${props.error ?? "failed"}`;
    default:
      return "";
  }
});
const percent = computed(() =>
  props.total ? Math.min(100, (props.loaded / props.total) * 100) : 0,
);
const dock = { [BOTTOM_DOCK_ATTR]: "" };
</script>

<template>
  <div :class="gridFooterClass" v-bind="dock" data-test="table-load-all">
    <ProgressBar
      v-if="phase === 'loading' && total"
      :value="percent"
      :show-value="false"
      aria-label="Rows loaded"
      class="h-1.5 w-24"
    />
    <span
      role="status"
      class="px-2 text-xs text-muted-color"
      :class="phase === 'error' && 'text-rose-600 dark:text-rose-400'"
      data-test="table-load-all-status"
      >{{ status }}</span
    >
    <Button
      v-if="phase === 'loading'"
      type="button"
      size="small"
      variant="outlined"
      severity="secondary"
      label="Stop"
      data-test="table-load-all-stop"
      @click="emit('stop')"
    />
    <Button
      v-else-if="phase === 'stopped' || phase === 'error'"
      type="button"
      size="small"
      variant="outlined"
      severity="secondary"
      label="Load again"
      data-test="table-load-all-reload"
      @click="emit('reload')"
    />
    <Button
      type="button"
      size="small"
      variant="text"
      severity="secondary"
      label="Show pages"
      data-test="table-load-all-pages"
      @click="emit('pages')"
    />
  </div>
</template>
