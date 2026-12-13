<script setup lang="ts">
import Button from "primevue/button";
import AppIcon from "@/components/AppIcon.vue";

defineProps<{ panes: number; stopShortcut: string }>();
const emit = defineEmits<{ stop: [] }>();
</script>

<template>
  <div
    class="flex h-8 shrink-0 items-center gap-2 border-b border-amber-500 bg-amber-400 px-3 text-sm font-medium text-amber-950 dark:border-amber-400 dark:bg-amber-500"
    data-test="terminal-broadcast-banner"
  >
    <AppIcon
      :icon="{ type: 'lucide', value: 'radio-tower' }"
      :size="15"
      aria-hidden="true"
    />
    <span data-test="terminal-broadcast"
      >Broadcasting to {{ panes }} panes</span
    >
    <span class="hidden truncate font-normal sm:inline">
      — everything you type goes to every pane of this tab
    </span>
    <Button
      type="button"
      size="small"
      class="ml-auto"
      :pt="{
        root: 'inline-flex h-6 shrink-0 items-center gap-1.5 rounded-md bg-amber-950 px-2.5 text-xs font-semibold text-amber-50 hover:bg-amber-900 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-amber-950',
      }"
      @click="emit('stop')"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'square' }" :size="11" />
      Stop broadcasting
      <kbd class="font-sans font-normal opacity-75">{{ stopShortcut }}</kbd>
    </Button>
  </div>
</template>
