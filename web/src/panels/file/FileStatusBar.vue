<script setup lang="ts">
import Button from "primevue/button";

defineProps<{
  label: string;
  size?: string;
  selection?: string;
  capped: boolean;
  hasMore: boolean;
  canLoadMore: boolean;
  loadingMore: boolean;
}>();
const emit = defineEmits<{ "load-more": [] }>();
</script>

<template>
  <div
    data-bottom-dock
    class="flex shrink-0 flex-wrap items-center gap-x-1.5 gap-y-1 border-t border-surface-200 px-3 py-1.5 text-xs text-muted-color select-none dark:border-surface-800"
  >
    <span class="tabular-nums">{{ label }}</span>
    <span v-if="size" class="tabular-nums">· {{ size }}</span>
    <slot />
    <span
      v-if="selection"
      class="font-medium text-primary-600 tabular-nums dark:text-primary-300"
    >
      · {{ selection }}
    </span>
    <span v-if="capped && hasMore" class="min-w-0 truncate">
      listing paused — refine your filter
    </span>
    <Button
      v-else-if="canLoadMore"
      type="button"
      text
      size="small"
      class="ml-auto"
      :label="loadingMore ? 'Loading…' : 'Load more'"
      :disabled="loadingMore"
      @click="emit('load-more')"
    />
  </div>
</template>
