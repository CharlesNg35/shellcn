<script setup lang="ts">
import Select from "primevue/select";
import { computed, useId } from "vue";
import {
  useFileBrowserTargets,
  type FileBrowserTarget,
} from "./composables/useFileBrowserTargets";

// Picks which connection the right pane browses: this one by default, or any
// other connection's file browser, to copy or move files between them.
const props = defineProps<{ connectionId: string }>();
const model = defineModel<FileBrowserTarget | null>({ required: true });

const { targets, loading, load } = useFileBrowserTargets();
const labelId = `${useId()}-browse`;
const SAME = "self";

const options = computed(() => [
  { key: SAME, label: "This connection" },
  ...targets.value
    .filter((t) => t.connectionId !== props.connectionId)
    .map((t) => ({ key: t.key, label: t.label })),
]);

const selected = computed({
  get: () => model.value?.key ?? SAME,
  set: (key: string) => {
    model.value = targets.value.find((t) => t.key === key) ?? null;
  },
});
</script>

<template>
  <div
    class="flex items-center gap-2 border-b border-surface-200 px-2 py-1 dark:border-surface-700"
  >
    <span
      :id="labelId"
      class="shrink-0 text-xs text-surface-500 dark:text-surface-400"
    >
      Browse
    </span>
    <Select
      v-model="selected"
      :aria-labelledby="labelId"
      :options="options"
      option-label="label"
      option-value="key"
      :loading="loading"
      filter
      filter-placeholder="Find connection"
      size="small"
      class="min-w-0 flex-1"
      data-test="file-pane-target"
      @show="!targets.length && load()"
    />
  </div>
</template>
