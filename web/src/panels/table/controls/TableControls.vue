<script setup lang="ts">
import { useId } from "vue";
import ToggleSwitch from "primevue/toggleswitch";
import Select from "primevue/select";
import type { TableControl } from "@/types/projection";
import { isToggle } from "./useTableControls";

defineProps<{
  controls: readonly TableControl[];
  value: (ctrl: TableControl) => string;
  disabled?: boolean;
}>();

const emit = defineEmits<{
  toggle: [ctrl: TableControl, on: boolean];
  select: [ctrl: TableControl, value: string];
}>();

const id = useId();
</script>

<template>
  <div
    class="flex shrink-0 items-center gap-3"
    role="group"
    aria-label="Table filters"
    data-test="table-controls"
  >
    <template v-for="ctrl in controls" :key="ctrl.param">
      <span v-if="isToggle(ctrl)" class="inline-flex items-center gap-2">
        <ToggleSwitch
          :input-id="`${id}-${ctrl.param}`"
          :model-value="value(ctrl) !== ''"
          :disabled="disabled"
          :data-test="`table-control-${ctrl.param}`"
          @update:model-value="emit('toggle', ctrl, Boolean($event))"
        />
        <label
          :for="`${id}-${ctrl.param}`"
          class="cursor-pointer text-xs whitespace-nowrap text-surface-700 select-none dark:text-surface-200"
          >{{ ctrl.label }}</label
        >
      </span>
      <Select
        v-else
        :model-value="value(ctrl)"
        :options="ctrl.options ?? []"
        option-label="label"
        option-value="value"
        :aria-label="ctrl.label"
        :title="ctrl.label"
        :disabled="disabled"
        size="small"
        class="!w-40 min-w-0"
        :data-test="`table-control-${ctrl.param}`"
        @update:model-value="emit('select', ctrl, String($event ?? ''))"
      />
    </template>
  </div>
</template>
