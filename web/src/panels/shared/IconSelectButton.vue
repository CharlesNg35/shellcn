<script setup lang="ts" generic="T">
import SelectButton from "primevue/selectbutton";
import AppIcon from "@/components/AppIcon.vue";

// A PrimeVue SelectButton of icon-only options: one is always chosen, and
// each icon carries its label as a tooltip and for screen readers.
defineProps<{ options: { label: string; value: T; icon: string }[] }>();
const model = defineModel<T>({ required: true });
</script>

<template>
  <SelectButton
    v-model="model"
    :options="options"
    option-label="label"
    option-value="value"
    :allow-empty="false"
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
</template>
