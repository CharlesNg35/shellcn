<script setup lang="ts">
import AppIcon from "@/components/AppIcon.vue";

defineProps<{ text: string; canUpload?: boolean }>();
</script>

<template>
  <div
    role="status"
    aria-live="polite"
    class="m-3 flex flex-col items-center justify-center gap-2 rounded-lg px-6 py-10 text-center"
    :class="
      canUpload
        ? 'border-2 border-dashed border-surface-200 dark:border-surface-800'
        : ''
    "
  >
    <AppIcon
      :icon="{
        type: 'lucide',
        value: canUpload ? 'upload-cloud' : 'folder-open',
      }"
      :size="28"
      class="text-surface-300 dark:text-surface-600"
    />
    <p class="text-sm text-surface-500 dark:text-surface-400">{{ text }}</p>
    <p v-if="canUpload" class="text-xs text-surface-400 dark:text-surface-500">
      Drop files here or use Upload to add some.
    </p>
  </div>
</template>
