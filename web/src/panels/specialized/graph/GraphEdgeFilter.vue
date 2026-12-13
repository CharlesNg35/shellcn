<script setup lang="ts">
import { ref } from "vue";
import Button from "primevue/button";
import { useRovingFocus } from "@/composables/useRovingFocus";
import { edgeColor } from "./model";

defineProps<{ labels: string[]; hidden: ReadonlySet<string> }>();
const emit = defineEmits<{ toggle: [label: string] }>();

const root = ref<HTMLElement | null>(null);
const roving = useRovingFocus(root, "[data-edge-label]");
</script>

<template>
  <div
    ref="root"
    class="flex shrink-0 flex-wrap items-center gap-1.5 border-b border-surface-200 px-3 py-2 dark:border-surface-800"
    role="toolbar"
    aria-label="Edge types"
    @keydown="roving.onKeydown"
    @focusin="roving.onFocusin"
  >
    <Button
      v-for="(label, index) in labels"
      :key="label"
      size="small"
      rounded
      severity="secondary"
      :variant="hidden.has(label) ? 'outlined' : 'text'"
      :aria-pressed="!hidden.has(label)"
      :class="{ 'opacity-50': hidden.has(label) }"
      :tabindex="roving.tabindex(index, labels.length)"
      :data-edge-label="label"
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
