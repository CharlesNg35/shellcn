<script setup lang="ts">
import AppIcon from "@/components/AppIcon.vue";

// A boolean reads as an icon plus a visually hidden word, so it scans fast in
// grids and detail views and still announces "Yes"/"No".
withDefaults(
  defineProps<{
    value: boolean;
    compact?: boolean;
    words?: [string, string];
  }>(),
  { words: () => ["Yes", "No"] },
);
</script>

<template>
  <span
    v-tooltip.top="compact ? (value ? words[0] : words[1]) : undefined"
    data-bool
    :data-value="value"
    class="inline-flex items-center gap-1.5"
    :class="
      value ? 'text-emerald-700 dark:text-emerald-400' : 'text-muted-color'
    "
  >
    <AppIcon
      :icon="{ type: 'lucide', value: value ? 'circle-check' : 'circle-minus' }"
      :size="compact ? 14 : 15"
      aria-hidden="true"
    />
    <span :class="compact ? 'sr-only' : ''">{{
      value ? words[0] : words[1]
    }}</span>
  </span>
</template>
