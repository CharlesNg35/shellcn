<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from "vue";
import Button from "primevue/button";
import InputText from "primevue/inputtext";
import Tooltip from "primevue/tooltip";
import AppIcon from "@/components/AppIcon.vue";
import type { SearchMatches } from "./useTerminalSearch";

const query = defineModel<string>("query", { required: true });
const caseSensitive = defineModel<boolean>("caseSensitive", {
  required: true,
});
const props = defineProps<{ matches: SearchMatches }>();
const emit = defineEmits<{ next: []; previous: []; close: [] }>();
const vTooltip = Tooltip;

const input = ref<{ $el: HTMLElement } | null>(null);
const summary = computed(() => {
  if (!query.value) return "";
  const { current, total } = props.matches;
  return total ? `${current} of ${total}` : "No results";
});

const iconButton =
  "flex h-7 w-7 shrink-0 items-center justify-center rounded p-0 text-surface-600 transition-colors hover:bg-surface-100 dark:text-surface-300 dark:hover:bg-surface-800";

async function focus(): Promise<void> {
  await nextTick();
  const el = input.value?.$el;
  const field =
    el instanceof HTMLInputElement ? el : el?.querySelector("input");
  field?.focus();
  field?.select();
}

onMounted(focus);
defineExpose({ focus });
</script>

<template>
  <div
    role="search"
    aria-label="Find in terminal output"
    class="flex items-center gap-1 rounded-md border border-surface-200 bg-surface-0 p-1 shadow-lg dark:border-surface-700 dark:bg-surface-900"
  >
    <InputText
      ref="input"
      v-model="query"
      placeholder="Find"
      aria-label="Find in terminal"
      :pt="{ root: 'h-7 w-44 max-w-full min-w-0 text-xs' }"
      @keydown.enter.exact.prevent="emit('next')"
      @keydown.shift.enter.prevent="emit('previous')"
      @keydown.esc.prevent="emit('close')"
    />
    <span
      class="min-w-16 px-1 text-center text-[11px] text-surface-500 tabular-nums dark:text-surface-400"
      role="status"
      aria-live="polite"
      data-test="terminal-search-count"
      >{{ summary }}</span
    >
    <Button
      v-tooltip.bottom="'Match case'"
      type="button"
      text
      severity="secondary"
      aria-label="Match case"
      :aria-pressed="caseSensitive"
      :pt="{
        root: [
          iconButton,
          caseSensitive
            ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/50 dark:text-primary-200'
            : '',
        ],
      }"
      @click="caseSensitive = !caseSensitive"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'case-sensitive' }" :size="15" />
    </Button>
    <Button
      v-tooltip.bottom="'Previous match (Shift+Enter)'"
      type="button"
      text
      severity="secondary"
      aria-label="Previous match"
      :pt="{ root: iconButton }"
      @click="emit('previous')"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'chevron-up' }" :size="15" />
    </Button>
    <Button
      v-tooltip.bottom="'Next match (Enter)'"
      type="button"
      text
      severity="secondary"
      aria-label="Next match"
      :pt="{ root: iconButton }"
      @click="emit('next')"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'chevron-down' }" :size="15" />
    </Button>
    <Button
      v-tooltip.bottom="'Close (Esc)'"
      type="button"
      text
      severity="secondary"
      aria-label="Close search"
      :pt="{ root: iconButton }"
      @click="emit('close')"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'x' }" :size="15" />
    </Button>
  </div>
</template>
