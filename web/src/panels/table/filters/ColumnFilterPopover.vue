<script setup lang="ts">
import { computed, nextTick, ref, useId } from "vue";
import Popover from "primevue/popover";
import Select from "primevue/select";
import InputText from "primevue/inputtext";
import Button from "primevue/button";
import type {
  ColumnFilter,
  Column as ColumnSpec,
  FilterOp as FilterOpValue,
} from "@/types/projection";
import { fieldLabel, inputClass } from "@/primevue/preset";
import { FILTER_OP_LABELS, filterOpsFor, isUnaryOp } from "./filterOps";

const emit = defineEmits<{
  apply: [filter: ColumnFilter];
  clear: [field: string];
}>();

const popover = ref<InstanceType<typeof Popover> | null>(null);
const column = ref<ColumnSpec | null>(null);
const op = ref<FilterOpValue>("contains");
const value = ref("");
const valueInput = ref<{ $el: HTMLInputElement } | null>(null);
const opId = useId();
const valueId = useId();

const options = computed(() =>
  column.value
    ? filterOpsFor(column.value).map((o) => ({
        value: o,
        label: FILTER_OP_LABELS[o],
      }))
    : [],
);
const unary = computed(() => isUnaryOp(op.value));
const canApply = computed(() => unary.value || value.value.trim() !== "");

function open(
  event: Event,
  col: ColumnSpec,
  current?: ColumnFilter,
  anchor?: HTMLElement,
): void {
  column.value = col;
  const ops = filterOpsFor(col);
  op.value = current?.op ?? ops[0];
  value.value = current?.value ?? "";
  popover.value?.show(event, anchor ?? event.currentTarget);
  void nextTick(() => valueInput.value?.$el?.focus());
}

function apply(): void {
  if (!column.value || !canApply.value) return;
  emit("apply", {
    field: column.value.key,
    op: op.value,
    value: unary.value ? undefined : value.value,
  });
  popover.value?.hide();
}

function clear(): void {
  if (column.value) emit("clear", column.value.key);
  popover.value?.hide();
}

defineExpose({ open });
</script>

<template>
  <Popover ref="popover" data-test="column-filter-popover">
    <form
      v-if="column"
      class="flex w-72 flex-col gap-3"
      @submit.prevent="apply"
    >
      <p class="text-sm font-semibold text-surface-800 dark:text-surface-100">
        Filter {{ column.label }}
      </p>
      <div class="flex flex-col gap-1.5">
        <label :id="`${opId}-label`" :for="opId" :class="fieldLabel"
          >Condition</label
        >
        <Select
          v-model="op"
          :input-id="opId"
          :aria-labelledby="`${opId}-label`"
          :options="options"
          option-label="label"
          option-value="value"
          size="small"
          class="w-full"
        />
      </div>
      <div v-if="!unary" class="flex flex-col gap-1.5">
        <label :for="valueId" :class="fieldLabel">Value</label>
        <InputText
          :id="valueId"
          ref="valueInput"
          v-model="value"
          :class="inputClass"
          data-test="column-filter-value"
          autocomplete="off"
        />
      </div>
      <div class="flex justify-end gap-2">
        <Button
          type="button"
          size="small"
          severity="secondary"
          variant="text"
          label="Clear"
          @click="clear"
        />
        <Button
          type="submit"
          size="small"
          label="Apply"
          :disabled="!canApply"
          data-test="column-filter-apply"
        />
      </div>
    </form>
  </Popover>
</template>
