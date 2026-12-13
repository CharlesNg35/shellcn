<script setup lang="ts">
import {
  MAX_EDITOR_HEIGHT,
  MIN_EDITOR_HEIGHT,
  type EditorResize,
} from "./useEditorResize";

// The editor keeps a remembered pixel height, which PrimeVue's percent-based
// Splitter cannot hold, so the divider is a plain WAI-ARIA separator.
defineProps<{ resize: EditorResize }>();
</script>

<template>
  <div
    data-test="query-editor-resizer"
    role="separator"
    aria-orientation="horizontal"
    aria-label="Resize query editor"
    title="Drag to resize the editor (double-click to reset)"
    tabindex="0"
    :aria-valuemin="MIN_EDITOR_HEIGHT"
    :aria-valuemax="MAX_EDITOR_HEIGHT"
    :aria-valuenow="resize.height.value"
    class="group relative h-2.5 shrink-0 cursor-row-resize touch-none border-y border-surface-200 bg-surface-50 transition-colors hover:bg-primary-500/10 focus-visible:bg-primary-500/15 focus-visible:outline-none dark:border-surface-800 dark:bg-surface-900"
    :class="{
      'bg-primary-500/10 dark:bg-primary-500/10': resize.resizing.value,
    }"
    @pointerdown="resize.start"
    @dblclick="resize.reset"
    @keydown="resize.onKeydown"
  >
    <span
      class="pointer-events-none absolute top-1/2 left-1/2 h-0.5 w-8 -translate-x-1/2 -translate-y-1/2 rounded-full bg-surface-300 transition-colors group-hover:bg-primary-500/70 group-focus-visible:bg-primary-500/70 dark:bg-surface-700"
      :class="{
        'bg-primary-500/80 dark:bg-primary-500/80': resize.resizing.value,
      }"
    />
  </div>
</template>
