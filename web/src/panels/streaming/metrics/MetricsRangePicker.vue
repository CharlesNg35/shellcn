<script setup lang="ts">
import SelectButton from "primevue/selectbutton";
import { segmentTextOption } from "@/primevue/preset";
import { METRIC_RANGES } from "./metricsRange";

const range = defineModel<number>({ required: true });
</script>

<template>
  <SelectButton
    v-model="range"
    :options="METRIC_RANGES"
    option-label="label"
    option-value="value"
    :allow-empty="false"
    aria-label="Time range"
    data-test="metrics-range"
    :pt="{
      pcToggleButton: {
        root: { class: segmentTextOption() },
      },
    }"
  >
    <template #option="{ option }">
      <span :title="option.title">{{ option.label }}</span>
    </template>
  </SelectButton>
</template>
