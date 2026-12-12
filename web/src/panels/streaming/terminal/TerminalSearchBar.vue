<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from "vue";
import Button from "primevue/button";
import InputText from "primevue/inputtext";
import Tooltip from "primevue/tooltip";
import AppIcon from "@/components/AppIcon.vue";
import type { SearchMatches, SearchOptions } from "./useTerminalSearch";

const query = defineModel<string>("query", { required: true });
const options = defineModel<SearchOptions>("options", { required: true });
const props = defineProps<{
  matches: SearchMatches;
  error: string | null;
  busy: boolean;
}>();
const emit = defineEmits<{ next: []; previous: []; close: [] }>();
const vTooltip = Tooltip;

const input = ref<{ $el: HTMLElement } | null>(null);
const toggles: { key: keyof SearchOptions; label: string; icon: string }[] = [
  { key: "caseSensitive", label: "Match case", icon: "case-sensitive" },
  { key: "wholeWord", label: "Match whole word", icon: "whole-word" },
  { key: "regex", label: "Use regular expression", icon: "regex" },
];

function toggle(key: keyof SearchOptions): void {
  options.value = { ...options.value, [key]: !options.value[key] };
}

const summary = computed(() => {
  if (!query.value) return "";
  if (props.error) return props.error;
  if (props.busy) return "Searching…";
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
      :invalid="!!error"
      :aria-invalid="!!error || undefined"
      :pt="{ root: 'h-7 w-44 max-w-full min-w-0 text-xs' }"
      @keydown.enter.exact.prevent="emit('next')"
      @keydown.shift.enter.prevent="emit('previous')"
      @keydown.esc.prevent="emit('close')"
    />
    <span
      :class="[
        'w-24 shrink-0 truncate px-1 text-center text-[11px] tabular-nums',
        error
          ? 'text-red-600 dark:text-red-400'
          : 'text-surface-500 dark:text-surface-400',
      ]"
      role="status"
      aria-live="polite"
      data-test="terminal-search-count"
      >{{ summary }}</span
    >
    <Button
      v-for="option in toggles"
      :key="option.key"
      v-tooltip.bottom="option.label"
      type="button"
      text
      severity="secondary"
      :aria-label="option.label"
      :aria-pressed="options[option.key]"
      :pt="{
        root: [
          iconButton,
          options[option.key]
            ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/50 dark:text-primary-200'
            : '',
        ],
      }"
      @click="toggle(option.key)"
    >
      <AppIcon :icon="{ type: 'lucide', value: option.icon }" :size="15" />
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
