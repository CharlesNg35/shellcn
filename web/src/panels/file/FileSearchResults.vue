<script setup lang="ts">
import { computed, ref } from "vue";
import Button from "primevue/button";
import AppIcon from "@/components/AppIcon.vue";
import SkeletonList from "@/components/SkeletonList.vue";
import AppAlert from "@/components/AppAlert.vue";
import PanelError from "../shared/PanelError.vue";
import type { FileEntry, FileSearchResult } from "@/types/projection";
import { naturalCompare } from "@/lib/naturalCompare";
import { entryIcon, formatBytes } from "./fileTypes";
import { relativeTo, SEARCH_LIMIT_TEXT } from "./composables/useFileSearch";
import FileEmptyState from "./FileEmptyState.vue";

const props = defineProps<{
  term: string;
  root: string;
  running: boolean;
  error: string | null;
  result: FileSearchResult | null;
}>();
const emit = defineEmits<{
  open: [entry: FileEntry];
  reveal: [entry: FileEntry];
  cancel: [];
  close: [];
  retry: [];
}>();

const items = computed(() =>
  [...(props.result?.items ?? [])].sort((a, b) =>
    naturalCompare(
      relativeTo(props.root, a.path),
      relativeTo(props.root, b.path),
    ),
  ),
);

const heading = computed(() => {
  if (props.running) return `Searching for “${props.term}” in ${props.root}…`;
  const n = items.value.length;
  return `${n} ${n === 1 ? "match" : "matches"} for “${props.term}” in ${props.root}`;
});

// One tab stop for the list; arrows, Home and End move it, Enter or Space
// acts on the focused match.
const list = ref<HTMLElement | null>(null);
const active = ref(0);

function activate(entry: FileEntry): void {
  if (entry.isDir) emit("open", entry);
  else emit("reveal", entry);
}

function focusHit(index: number): void {
  const n = items.value.length;
  if (!n) return;
  active.value = Math.max(0, Math.min(n - 1, index));
  list.value
    ?.querySelector<HTMLElement>(`[data-hit="${active.value}"]`)
    ?.focus();
}

function onKeydown(event: KeyboardEvent, index: number): void {
  const moves: Record<string, number> = {
    ArrowDown: index + 1,
    ArrowUp: index - 1,
    Home: 0,
    End: items.value.length - 1,
  };
  if (event.key in moves) {
    event.preventDefault();
    focusHit(moves[event.key]!);
  } else if (event.key === "Enter" || event.key === " ") {
    event.preventDefault();
    activate(items.value[index]!);
  }
}

function parentLabel(entry: FileEntry): string {
  const rel = relativeTo(props.root, entry.path);
  const idx = rel.lastIndexOf("/");
  return idx > 0 ? rel.slice(0, idx) : "";
}
</script>

<template>
  <div
    class="flex h-full min-h-0 flex-col"
    role="region"
    aria-label="Search results"
  >
    <div
      class="flex shrink-0 items-center gap-2 border-b border-surface-200 px-3 py-1.5 dark:border-surface-800"
    >
      <AppIcon
        :icon="{ type: 'lucide', value: 'folder-search' }"
        :size="15"
        class="shrink-0 text-primary-500"
      />
      <p
        class="min-w-0 flex-1 truncate text-xs text-surface-600 dark:text-surface-300"
        role="status"
        aria-live="polite"
      >
        {{ heading }}
      </p>
      <Button
        v-if="running"
        type="button"
        size="small"
        text
        severity="secondary"
        label="Stop"
        @click="emit('cancel')"
      />
      <Button
        type="button"
        size="small"
        severity="secondary"
        label="Back to folder"
        @click="emit('close')"
      >
        <template #icon>
          <AppIcon :icon="{ type: 'lucide', value: 'arrow-left' }" :size="14" />
        </template>
      </Button>
    </div>
    <div v-if="result?.truncated && result.reason" class="shrink-0 px-3 pt-2">
      <AppAlert tone="info">{{ SEARCH_LIMIT_TEXT[result.reason] }}</AppAlert>
    </div>
    <div class="min-h-0 flex-1 overflow-y-auto">
      <SkeletonList v-if="running" />
      <PanelError
        v-else-if="error"
        :message="error"
        retryable
        @retry="emit('retry')"
      />
      <FileEmptyState
        v-else-if="result && !items.length"
        :text="`Nothing under ${root} is named like “${term}”.`"
      />
      <ul
        v-else
        ref="list"
        role="listbox"
        aria-label="Matches"
        class="divide-y divide-surface-100 dark:divide-surface-800/70"
      >
        <li
          v-for="(entry, i) in items"
          :key="entry.path"
          role="option"
          :data-hit="i"
          :aria-selected="i === active"
          :aria-label="entry.path"
          :tabindex="i === active ? 0 : -1"
          :title="
            entry.isDir
              ? `Open ${entry.path}`
              : `Show ${entry.path} in its folder`
          "
          class="group flex cursor-default items-center gap-2 px-3 py-2 text-sm outline-none select-none hover:bg-surface-100 focus-visible:ring-2 focus-visible:ring-primary-500/35 focus-visible:ring-inset dark:hover:bg-surface-800"
          @click="activate(entry)"
          @focus="active = i"
          @keydown="onKeydown($event, i)"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: entryIcon(entry) }"
            :size="16"
            class="shrink-0"
            :class="
              entry.isDir
                ? 'text-amber-500 dark:text-amber-400'
                : 'text-surface-400'
            "
          />
          <span class="min-w-0 truncate text-surface-700 dark:text-surface-200">
            {{ entry.name }}
          </span>
          <span
            v-if="parentLabel(entry)"
            class="min-w-0 flex-1 truncate text-xs text-surface-400"
            >in {{ parentLabel(entry) }}</span
          >
          <span v-else class="flex-1" />
          <span
            v-if="!entry.isDir && entry.size !== undefined"
            class="shrink-0 text-xs text-surface-400 tabular-nums"
            >{{ formatBytes(entry.size) }}</span
          >
        </li>
      </ul>
    </div>
  </div>
</template>
