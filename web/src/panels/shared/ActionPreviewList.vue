<script setup lang="ts">
import Message from "primevue/message";
import SkeletonList from "@/components/SkeletonList.vue";
import type { PreviewItem } from "./useActionPreview";

defineProps<{
  items: PreviewItem[];
  loading: boolean;
  error: string | null;
  summary: string;
  emptyText: string;
}>();
</script>

<template>
  <section class="flex min-w-0 flex-col gap-2" aria-live="polite">
    <SkeletonList v-if="loading" :rows="3" />
    <Message v-else-if="error" severity="error">{{ error }}</Message>
    <p
      v-else-if="!items.length"
      class="rounded-md border border-dashed border-surface-300 px-3 py-4 text-center text-sm text-surface-500 dark:border-surface-700 dark:text-surface-400"
      data-test="preview-empty"
    >
      {{ emptyText }}
    </p>
    <template v-else>
      <p
        class="text-sm font-medium text-surface-800 dark:text-surface-100"
        data-test="preview-summary"
      >
        {{ summary }}
      </p>
      <ul
        class="max-h-64 divide-y divide-surface-200 overflow-auto rounded-md border border-surface-200 text-sm dark:divide-surface-700 dark:border-surface-700"
        aria-label="Affected items"
      >
        <li
          v-for="(item, i) in items"
          :key="i"
          class="flex min-w-0 items-baseline gap-3 px-3 py-1.5"
        >
          <span
            class="min-w-0 flex-1 truncate font-mono text-xs text-surface-800 dark:text-surface-100"
            :title="item.label"
            >{{ item.label }}</span
          >
          <span
            v-if="item.detail"
            class="max-w-[40%] truncate text-xs text-surface-500 dark:text-surface-400"
            :title="item.detail"
            >{{ item.detail }}</span
          >
          <span
            v-if="item.size"
            class="w-20 shrink-0 text-right text-xs text-surface-600 tabular-nums dark:text-surface-300"
            >{{ item.size }}</span
          >
        </li>
      </ul>
    </template>
  </section>
</template>
