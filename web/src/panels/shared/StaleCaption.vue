<script setup lang="ts">
import AppIcon from "@/components/AppIcon.vue";

defineProps<{ caption?: string }>();
</script>

<template>
  <p
    v-if="caption"
    class="flex min-w-0 items-center gap-1 text-xs text-muted-color"
    data-test="stale-caption"
  >
    <AppIcon :icon="{ type: 'lucide', value: 'history' }" :size="12" />
    <span class="truncate">{{ caption }}</span>
  </p>
</template>
