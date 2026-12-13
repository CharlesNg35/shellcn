<script setup lang="ts">
import { computed, ref } from "vue";
import Button from "primevue/button";
import AppIcon from "@/components/AppIcon.vue";
import SkeletonList from "@/components/SkeletonList.vue";
import AppAlert from "@/components/AppAlert.vue";
import PanelError from "../shared/PanelError.vue";
import type { FileEntry, FileSearchResult } from "@/types/projection";
import { naturalCompare } from "@/lib/naturalCompare";
import { formatBytes, iconFor } from "./fileTypes";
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

const list = ref<HTMLElement | null>(null);
function onKeydown(event: KeyboardEvent): void {
  if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
  const rows = [
    ...(list.value?.querySelectorAll<HTMLElement>("button[data-hit]") ?? []),
  ];
  const at = rows.indexOf(document.activeElement as HTMLElement);
  const next = rows[at + (event.key === "ArrowDown" ? 1 : -1)];
  if (!next) return;
  event.preventDefault();
  next.focus();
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
        class="divide-y divide-surface-100 dark:divide-surface-800/70"
        aria-label="Matches"
        @keydown="onKeydown"
      >
        <li
          v-for="entry in items"
          :key="entry.path"
          class="group flex items-center hover:bg-surface-100 dark:hover:bg-surface-800"
        >
          <button
            type="button"
            data-hit
            class="flex w-full min-w-0 items-center gap-2 px-3 py-2 text-left text-sm focus-visible:ring-2 focus-visible:ring-primary-500/35 focus-visible:outline-none focus-visible:ring-inset"
            :aria-label="
              entry.isDir ? `Open ${entry.path}` : `Show ${entry.path}`
            "
            :title="entry.path"
            @click="entry.isDir ? emit('open', entry) : emit('reveal', entry)"
          >
            <AppIcon
              :icon="{
                type: 'lucide',
                value: iconFor(entry.name, entry.isDir),
              }"
              :size="16"
              class="shrink-0"
              :class="
                entry.isDir
                  ? 'text-amber-500 dark:text-amber-400'
                  : 'text-surface-400'
              "
            />
            <span
              class="min-w-0 truncate text-surface-700 dark:text-surface-200"
            >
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
          </button>
        </li>
      </ul>
    </div>
  </div>
</template>
