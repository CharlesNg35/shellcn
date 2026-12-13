<script setup lang="ts">
import { useId } from "vue";
import AppIcon from "../AppIcon.vue";

defineProps<{
  title: string;
  icon: string;
  empty?: string;
  count?: number;
}>();

const headingId = useId();
</script>

<template>
  <section :aria-labelledby="headingId" class="flex flex-col gap-3">
    <h2
      :id="headingId"
      class="flex items-center gap-2 text-sm font-semibold text-surface-700 dark:text-surface-200"
    >
      <AppIcon
        :icon="{ type: 'lucide', value: icon }"
        :size="15"
        class="text-muted-color"
      />
      {{ title }}
      <span
        v-if="count"
        class="text-xs font-normal text-muted-color tabular-nums"
        >{{ count }}</span
      >
    </h2>
    <p
      v-if="empty && count === 0"
      class="rounded-lg border border-dashed border-surface-200 px-4 py-5 text-sm text-muted-color dark:border-surface-800"
    >
      {{ empty }}
    </p>
    <div
      v-else
      class="grid grid-cols-1 gap-2 sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4"
    >
      <slot />
    </div>
    <slot name="footer" />
  </section>
</template>
