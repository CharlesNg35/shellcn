<script setup lang="ts">
import Select from "primevue/select";
import type { StreamControl } from "@/types/projection";
import type { useStreamControls } from "../shared/useStreamControls";

const props = defineProps<{
  controls: StreamControl[];
  streamControls: ReturnType<typeof useStreamControls>;
}>();
const emit = defineEmits<{ change: [] }>();
const sc = props.streamControls;
</script>

<template>
  <template v-for="ctrl in props.controls" :key="ctrl.param">
    <div v-if="sc.visible(ctrl.param)" class="w-36 shrink-0">
      <Select
        v-model="sc.values[ctrl.param]"
        :options="sc.options.value[ctrl.param] ?? []"
        option-label="label"
        option-value="value"
        :placeholder="ctrl.label"
        :aria-label="ctrl.label"
        size="small"
        @change="emit('change')"
      />
    </div>
  </template>
  <span
    v-if="sc.hasVisible.value"
    class="mx-1 h-5 w-px shrink-0 bg-surface-200 dark:bg-surface-800"
    aria-hidden="true"
  />
</template>
