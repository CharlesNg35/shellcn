<script setup lang="ts">
import type { MenuItem } from "primevue/menuitem";
import AppIcon from "@/components/AppIcon.vue";

defineProps<{
  item: MenuItem;
  action: object;
  hasSubmenu?: boolean;
}>();
</script>

<template>
  <a v-bind="action" class="flex min-w-0 flex-1 items-center gap-2">
    <AppIcon
      v-if="item.appIcon"
      :icon="item.appIcon"
      :size="14"
      class="shrink-0 opacity-80"
    />
    <span v-else class="w-3.5 shrink-0" aria-hidden="true" />
    <span class="min-w-0 flex-1 truncate" :class="item.class">{{
      item.label
    }}</span>
    <!-- The item is named by its content; without a gap a screen reader
         reads the label and the shortcut as one word. -->
    <span v-if="item.shortcut" class="sr-only">, </span>
    <kbd
      v-if="item.shortcut"
      class="ml-4 shrink-0 font-sans text-[11px] text-muted-color"
      >{{ item.shortcut }}</kbd
    >
    <AppIcon
      v-if="hasSubmenu"
      :icon="{ type: 'lucide', value: 'chevron-right' }"
      :size="14"
      class="shrink-0 text-muted-color"
    />
  </a>
</template>
