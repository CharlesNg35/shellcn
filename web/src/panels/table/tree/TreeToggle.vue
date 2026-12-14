<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import AppIcon from "@/components/AppIcon.vue";
import { TREE_INDENT_PX } from "./treeIndent";

// The chevron at the start of a tree row's first cell. It is a pointer
// affordance only: keyboard users expand with the arrow keys on the cell.
const props = defineProps<{
  level: number;
  expandable: boolean;
  expanded: boolean;
  loading: boolean;
}>();
defineEmits<{ toggle: [] }>();

const style = computed(() => ({
  left: `calc(var(--grid-px, 1rem) + ${(props.level - 1) * TREE_INDENT_PX - 4}px)`,
}));
const PT = {
  root: "inline-flex h-5 w-5 items-center justify-center rounded text-surface-500 outline-none hover:bg-surface-200 hover:text-surface-900 dark:text-surface-400 dark:hover:bg-surface-700 dark:hover:text-surface-50",
};
</script>

<template>
  <span
    class="absolute top-1/2 z-[1] flex -translate-y-1/2 items-center"
    :style="style"
  >
    <span
      v-if="loading"
      data-test="tree-loading"
      class="m-1 h-3 w-3 rounded-full border-2 border-surface-200 border-t-primary-500 motion-safe:animate-spin dark:border-surface-700 dark:border-t-primary-500"
    />
    <Button
      v-else-if="expandable"
      type="button"
      size="small"
      text
      rounded
      severity="secondary"
      tabindex="-1"
      data-test="tree-toggle"
      :aria-label="expanded ? 'Collapse' : 'Expand'"
      :pt="PT"
      @click.stop="$emit('toggle')"
    >
      <AppIcon
        :icon="{ type: 'lucide', value: 'chevron-right' }"
        :size="14"
        :class="[
          'motion-safe:transition-transform motion-safe:duration-150',
          expanded && 'rotate-90',
        ]"
      />
    </Button>
  </span>
</template>
