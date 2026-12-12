<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import AppIcon from "@/components/AppIcon.vue";
import type { DockItem } from "@/stores/dock";

const props = defineProps<{ item: DockItem }>();
const emit = defineEmits<{ resume: []; close: [] }>();

const message = computed(() =>
  props.item.fromResponse
    ? `“${props.item.title}” was opened by an action and cannot be restored after a reload. Run the action again to reopen it.`
    : `“${props.item.title}” was not reconnected automatically because opening it needs your confirmation.`,
);
</script>

<template>
  <div
    data-test="dock-held"
    role="status"
    class="flex h-full flex-col items-center justify-center gap-3 px-6 py-6 text-center"
  >
    <AppIcon
      :icon="{ type: 'lucide', value: 'plug-zap' }"
      :size="20"
      class="text-surface-400"
    />
    <p class="max-w-md text-sm text-surface-500 dark:text-surface-400">
      {{ message }}
    </p>
    <div class="flex gap-2">
      <Button
        v-if="!item.fromResponse"
        size="small"
        :label="`Reconnect ${item.title}`"
        @click="emit('resume')"
      />
      <Button
        size="small"
        severity="secondary"
        outlined
        label="Close"
        @click="emit('close')"
      />
    </div>
  </div>
</template>
