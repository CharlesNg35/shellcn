<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import AppIcon from "@/components/AppIcon.vue";

const props = defineProps<{ pinned: boolean; title: string }>();
const emit = defineEmits<{ toggle: [] }>();

const label = computed(() =>
  props.pinned
    ? `Unpin ${props.title}`
    : `Pin ${props.title} so it stays connected`,
);

const rootClass = computed(
  () =>
    `h-4 w-4 p-0 transition-opacity ${
      props.pinned
        ? "text-primary-600 opacity-100 dark:text-primary-400"
        : "opacity-0 group-focus-within:opacity-60 group-hover:opacity-60 hover:opacity-100 focus-visible:opacity-100"
    }`,
);
</script>

<template>
  <Button
    type="button"
    text
    rounded
    severity="secondary"
    size="small"
    :aria-label="label"
    :aria-pressed="pinned"
    :title="label"
    data-test="tab-pin"
    :pt="{ root: rootClass }"
    @click.stop="emit('toggle')"
    @dblclick.stop
  >
    <AppIcon :icon="{ type: 'lucide', value: 'pin' }" :size="11" />
  </Button>
</template>
