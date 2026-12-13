<script setup lang="ts">
import { computed, ref } from "vue";
import { useElementSize } from "@vueuse/core";
import Checkbox from "primevue/checkbox";
import VirtualScroller from "primevue/virtualscroller";
import AppIcon from "@/components/AppIcon.vue";
import FileEmptyState from "./FileEmptyState.vue";
import SkeletonList from "@/components/SkeletonList.vue";
import PanelError from "../shared/PanelError.vue";
import type { FileEntry } from "@/types/projection";
import { entryIcon, formatBytes, formatDate, viewerFor } from "./fileTypes";

// Below this the responsive auto-fill grid renders in full; above it the cards
// are chunked into fixed-height rows so VirtualScroller can bound them.
const VIRTUAL_THRESHOLD = 100;
const CARD_MIN_WIDTH = 144;
const GRID_GAP = 12;
const GRID_PADDING = 32;
const ROW_HEIGHT = 140;
const LOAD_MORE_MARGIN = 3;

interface GridRow {
  key: string;
  items: FileEntry[];
}

const props = withDefaults(
  defineProps<{
    entries: FileEntry[];
    selectedPath?: string;
    loading: boolean;
    error?: string | null;
    emptyText?: string;
    selectable?: boolean;
    selectedPaths?: Set<string>;
    hasMore?: boolean;
    canUpload?: boolean;
    thumbnailUrl?: (entry: FileEntry) => string | undefined;
  }>(),
  {
    selectedPath: undefined,
    error: null,
    emptyText: "This folder is empty.",
    selectable: false,
    selectedPaths: () => new Set<string>(),
    hasMore: false,
    canUpload: false,
    thumbnailUrl: undefined,
  },
);
const emit = defineEmits<{
  select: [entry: FileEntry];
  open: [entry: FileEntry];
  retry: [];
  toggle: [entry: FileEntry];
  "load-more": [];
}>();

// Thumbnails load the image itself, so very large files keep their icon.
const THUMBNAIL_MAX_BYTES = 8 << 20;
const failedThumbs = ref(new Set<string>());

function thumbnail(entry: FileEntry): string | undefined {
  if (entry.isDir || failedThumbs.value.has(entry.path)) return undefined;
  if ((entry.size ?? 0) > THUMBNAIL_MAX_BYTES) return undefined;
  if (viewerFor(entry.name, entry.mime) !== "image") return undefined;
  return props.thumbnailUrl?.(entry);
}

function thumbFailed(entry: FileEntry): void {
  failedThumbs.value = new Set(failedThumbs.value).add(entry.path);
}

const gridEl = ref<HTMLElement | null>(null);
const { width } = useElementSize(gridEl);

const virtualized = computed(() => props.entries.length > VIRTUAL_THRESHOLD);
const columns = computed(() => {
  const usable = width.value - GRID_PADDING + GRID_GAP;
  return Math.max(1, Math.floor(usable / (CARD_MIN_WIDTH + GRID_GAP)));
});

const rows = computed<GridRow[]>(() => {
  if (!virtualized.value) return [{ key: "all", items: props.entries }];
  const size = columns.value;
  const out: GridRow[] = [];
  for (let i = 0; i < props.entries.length; i += size) {
    const items = props.entries.slice(i, i + size);
    out.push({ key: items[0]?.path ?? String(i), items });
  }
  return out;
});

function onScrollIndexChange(event: { last: number }): void {
  if (!props.hasMore) return;
  if (event.last >= rows.value.length - LOAD_MORE_MARGIN) emit("load-more");
}

// Roving focus: arrow keys move between grid cells (wrapping by column count
// derived from the rendered layout) so the grid is keyboard-navigable.
function cells(grid: HTMLElement): HTMLElement[] {
  return [...grid.querySelectorAll<HTMLElement>('[role="option"]')];
}

function columnCount(items: HTMLElement[]): number {
  if (items.length < 2) return items.length || 1;
  const top = items[0]!.offsetTop;
  let cols = 0;
  for (const item of items) {
    if (item.offsetTop !== top) break;
    cols += 1;
  }
  return cols || 1;
}

function moveFocus(event: KeyboardEvent, delta: number): void {
  const cell = event.currentTarget as HTMLElement;
  const grid = cell.closest<HTMLElement>('[role="listbox"]');
  if (!grid) return;
  const items = cells(grid);
  const index = items.indexOf(cell);
  const next = items[index + delta];
  if (next) {
    event.preventDefault();
    next.focus();
  }
}

function moveRow(event: KeyboardEvent, dir: 1 | -1): void {
  const cell = event.currentTarget as HTMLElement;
  const grid = cell.closest<HTMLElement>('[role="listbox"]');
  if (!grid) return;
  const items = cells(grid);
  moveFocus(event, dir * columnCount(items));
}

function activate(entry: FileEntry): void {
  if (entry.isDir) emit("open", entry);
  else emit("select", entry);
}
</script>

<template>
  <div ref="gridEl" class="h-full overflow-auto p-4">
    <SkeletonList v-if="loading" />
    <PanelError
      v-else-if="error"
      :message="error"
      retryable
      @retry="emit('retry')"
    />
    <FileEmptyState
      v-else-if="!entries.length"
      :text="emptyText"
      :can-upload="canUpload"
    />
    <VirtualScroller
      v-else
      :items="rows"
      :item-size="ROW_HEIGHT"
      :disabled="!virtualized"
      scroll-height="100%"
      class="h-full"
      @scroll-index-change="onScrollIndexChange"
    >
      <template
        #content="{ items: windowRows, styleClass, contentRef, contentStyle }"
      >
        <div
          :ref="contentRef"
          :class="styleClass"
          :style="contentStyle"
          role="listbox"
          aria-label="Files"
        >
          <div
            v-for="row in windowRows as GridRow[]"
            :key="row.key"
            class="grid gap-3"
            :class="
              virtualized
                ? ''
                : 'grid-cols-[repeat(auto-fill,minmax(9rem,1fr))]'
            "
            :style="
              virtualized
                ? {
                    height: `${ROW_HEIGHT}px`,
                    gridTemplateColumns: `repeat(${columns}, minmax(0, 1fr))`,
                  }
                : undefined
            "
          >
            <div
              v-for="(entry, i) in row.items"
              :key="entry.path"
              role="option"
              :aria-selected="selectedPath === entry.path"
              :tabindex="
                selectedPath === entry.path || (!selectedPath && i === 0)
                  ? 0
                  : -1
              "
              class="relative min-w-0 cursor-pointer rounded-lg border border-surface-200 bg-surface-0 p-3 text-left transition-colors hover:border-primary-300 hover:bg-primary-50/50 focus-visible:ring-2 focus-visible:ring-primary-500/35 focus-visible:outline-none dark:border-surface-800 dark:bg-surface-950 dark:hover:border-primary-500/60 dark:hover:bg-primary-500/10"
              :class="
                selectedPath === entry.path
                  ? 'border-primary-400 bg-primary-50 dark:border-primary-500 dark:bg-primary-500/10'
                  : ''
              "
              :aria-label="
                entry.isDir ? `Open ${entry.name}` : `Select ${entry.name}`
              "
              :title="entry.path"
              @click="activate(entry)"
              @dblclick="emit('open', entry)"
              @keydown.enter.prevent="activate(entry)"
              @keydown.space.prevent="activate(entry)"
              @keydown.right="moveFocus($event, 1)"
              @keydown.left="moveFocus($event, -1)"
              @keydown.down="moveRow($event, 1)"
              @keydown.up="moveRow($event, -1)"
            >
              <span
                v-if="selectable"
                class="absolute top-2 right-2"
                @click.stop
              >
                <Checkbox
                  :model-value="selectedPaths.has(entry.path)"
                  binary
                  :aria-label="`Select ${entry.name}`"
                  @update:model-value="emit('toggle', entry)"
                />
              </span>
              <img
                v-if="thumbnail(entry)"
                :src="thumbnail(entry)"
                alt=""
                loading="lazy"
                decoding="async"
                draggable="false"
                class="mb-2 h-12 w-full rounded object-contain"
                @error="thumbFailed(entry)"
              />
              <AppIcon
                v-else
                :icon="{
                  type: 'lucide',
                  value: entryIcon(entry),
                }"
                :size="28"
                class="mb-2"
                :class="
                  entry.isDir
                    ? 'text-amber-500 dark:text-amber-400'
                    : 'text-muted-color'
                "
              />
              <span
                class="block truncate text-sm font-medium text-surface-800 dark:text-surface-100"
                :title="entry.name"
              >
                {{ entry.name }}
              </span>
              <span class="mt-1 block truncate text-xs text-muted-color">
                {{ entry.isDir ? "Folder" : formatBytes(entry.size) }}
              </span>
              <span
                v-if="entry.modTime"
                class="text-muted-color/80 mt-0.5 block truncate text-xs tabular-nums"
              >
                {{ formatDate(entry.modTime) }}
              </span>
            </div>
          </div>
        </div>
      </template>
    </VirtualScroller>
  </div>
</template>
