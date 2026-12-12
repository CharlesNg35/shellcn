<script setup lang="ts">
import Button from "primevue/button";
import { edgeColor } from "./model";

defineProps<{ labels: string[]; hidden: ReadonlySet<string> }>();
const emit = defineEmits<{ toggle: [label: string] }>();
</script>

<template>
  <div
    class="flex shrink-0 flex-wrap items-center gap-1.5 border-b border-surface-200 px-3 py-2 dark:border-surface-800"
    role="group"
    aria-label="Edge types"
  >
    <Button
      v-for="label in labels"
      :key="label"
      size="small"
      rounded
      severity="secondary"
      :variant="hidden.has(label) ? 'outlined' : 'text'"
      :aria-pressed="!hidden.has(label)"
      :class="{ 'opacity-50': hidden.has(label) }"
      @click="emit('toggle', label)"
    >
      <span
        class="h-2 w-2 rounded-full"
        :style="{ backgroundColor: edgeColor(label) }"
      />
      {{ label }}
    </Button>
  </div>
</template>
