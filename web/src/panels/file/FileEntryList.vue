<script setup lang="ts">
import { computed, nextTick, ref, toRef, watch } from "vue";
import Checkbox from "primevue/checkbox";
import VirtualScroller from "primevue/virtualscroller";
import AppIcon from "@/components/AppIcon.vue";
import SkeletonList from "@/components/SkeletonList.vue";
import PanelError from "../shared/PanelError.vue";
import type { FileEntry } from "@/types/projection";
import {
  formatBytes,
  formatDate,
  iconFor,
  ownerLabel,
  type FileSortKey,
} from "./fileTypes";
import FileListHeader from "./FileListHeader.vue";
import FileEmptyState from "./FileEmptyState.vue";
import { useListKeyboard } from "./composables/useListKeyboard";

const VIRTUAL_THRESHOLD = 100;
const ROW_HEIGHT = 36;
// Rows short of the end at which the next page is requested.
const LOAD_MORE_MARGIN = 10;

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
    sortKey?: FileSortKey;
    sortDir?: "asc" | "desc";
    allSelected?: boolean;
    someSelected?: boolean;
  }>(),
  {
    selectedPath: undefined,
    error: null,
    emptyText: "This folder is empty.",
    selectable: false,
    selectedPaths: () => new Set<string>(),
    hasMore: false,
    canUpload: false,
    sortKey: "name",
    sortDir: "asc",
    allSelected: false,
    someSelected: false,
  },
);
const emit = defineEmits<{
  select: [entry: FileEntry];
  open: [entry: FileEntry];
  retry: [];
  toggle: [entry: FileEntry];
  "load-more": [];
  up: [];
  "select-range": [paths: string[]];
  "select-all": [];
  rename: [entry: FileEntry];
  delete: [entry: FileEntry];
  sort: [key: FileSortKey];
  "toggle-all": [];
  context: [event: Event, entry: FileEntry];
}>();

// Permission and owner columns appear only when the backend reports them.
const showMode = computed(() => props.entries.some((e) => Boolean(e.mode)));
const showOwner = computed(() => props.entries.some((e) => Boolean(e.owner)));

const virtualized = computed(() => props.entries.length > VIRTUAL_THRESHOLD);

function onScrollIndexChange(event: { last: number }): void {
  if (!props.hasMore) return;
  if (event.last >= props.entries.length - LOAD_MORE_MARGIN) emit("load-more");
}

const indexOf = computed(
  () => new Map(props.entries.map((e, i) => [e.path, i] as const)),
);
function rowIndex(entry: FileEntry): number {
  return indexOf.value.get(entry.path) ?? 0;
}

const root = ref<HTMLElement | null>(null);
const scroller = ref<InstanceType<typeof VirtualScroller> | null>(null);
const keyboard = useListKeyboard(toRef(props, "entries"));

// Roving tab stop: Tab enters the list once, on the row last focused (or the
// selected one), and arrows move within it. The stop follows its entry across
// refreshes; when that entry is gone it stays at the same position, so after a
// delete it lands on the next row.
const active = ref(0);
let activePath: string | undefined;

function setActive(index: number): void {
  active.value = index;
  activePath = props.entries[index]?.path;
}

watch(
  () => props.entries,
  async () => {
    const kept = activePath ? indexOf.value.get(activePath) : undefined;
    setActive(
      kept ?? Math.min(active.value, Math.max(props.entries.length - 1, 0)),
    );
    // A refresh that removes the focused row keeps focus in the list.
    const hadFocus = Boolean(root.value?.contains(document.activeElement));
    await nextTick();
    if (
      hadFocus &&
      props.entries.length &&
      !root.value?.contains(document.activeElement)
    )
      void focusRow(active.value);
  },
);
watch(
  () => props.selectedPath,
  (path) => {
    const selected = path ? indexOf.value.get(path) : undefined;
    if (selected !== undefined) setActive(selected);
  },
  { immediate: true },
);

// A virtualised list renders only a window; when the active row is outside
// it, the first rendered row holds the stop so Tab still reaches the list.
function tabStop(rows: FileEntry[]): number {
  if (rows.some((e) => rowIndex(e) === active.value)) return active.value;
  return rows.length ? rowIndex(rows[0]!) : active.value;
}

function rowButton(index: number): HTMLElement | null | undefined {
  return root.value?.querySelector<HTMLElement>(`button[data-row="${index}"]`);
}

// A row outside the rendered window is scrolled in first; focusing a rendered
// row scrolls it into view on its own.
async function focusRow(index: number): Promise<void> {
  if (!rowButton(index)) {
    scroller.value?.scrollToIndex(index);
    await nextTick();
  }
  setActive(index);
  rowButton(index)?.focus();
}

function onKeydown(event: KeyboardEvent, index: number): void {
  if (event.key === "ContextMenu" || (event.shiftKey && event.key === "F10")) {
    event.preventDefault();
    emit("context", event, props.entries[index]);
    return;
  }
  const action = keyboard.handle(event, index);
  if (!action) return;
  event.preventDefault();
  switch (action.kind) {
    case "focus":
      void focusRow(action.index);
      break;
    case "open": {
      const entry = props.entries[action.index];
      emit("open", entry);
      break;
    }
    case "toggle":
      if (props.selectable) emit("toggle", props.entries[action.index]);
      break;
    case "range":
      if (props.selectable) emit("select-range", action.paths);
      void focusRow(action.index);
      break;
    case "all":
      if (props.selectable) emit("select-all");
      break;
    case "up":
      emit("up");
      break;
    case "rename":
      emit("rename", props.entries[action.index]);
      break;
    case "delete":
      emit("delete", props.entries[action.index]);
      break;
  }
}

// After navigating, focus lands on the folder just left, or on the first row.
function focusEntry(path?: string): void {
  if (!props.entries.length) return;
  void focusRow(path ? (indexOf.value.get(path) ?? 0) : 0);
}

// After a dialog opened from the list closes, focus returns to the active row
// (the next one when the row it was opened on is gone).
function focusActive(): void {
  if (props.entries.length) void focusRow(active.value);
}

defineExpose({ focusEntry, focusActive });

// Shift-click on a checkbox selects everything from the last one clicked.
function onCheckClick(event: MouseEvent, index: number): void {
  if (!event.shiftKey) {
    keyboard.handle(new KeyboardEvent("keydown", { key: " " }), index);
    return;
  }
  event.preventDefault();
  event.stopPropagation();
  emit("select-range", keyboard.rangeTo(index));
}
</script>

<template>
  <div ref="root" class="@container flex h-full min-h-0 flex-col">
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
    <template v-else>
      <FileListHeader
        :sort-key="sortKey"
        :sort-dir="sortDir"
        :selectable="selectable"
        :all-selected="allSelected"
        :some-selected="someSelected"
        :show-mode="showMode"
        :show-owner="showOwner"
        @sort="emit('sort', $event)"
        @toggle-all="emit('toggle-all')"
      />
      <div class="min-h-0 flex-1 overflow-y-auto">
        <VirtualScroller
          ref="scroller"
          :items="entries"
          :item-size="ROW_HEIGHT"
          :disabled="!virtualized"
          scroll-height="100%"
          class="h-full"
          @scroll-index-change="onScrollIndexChange"
        >
          <template
            #content="{ items: rows, styleClass, contentRef, contentStyle }"
          >
            <ul
              :ref="contentRef"
              :class="[
                styleClass,
                'divide-y divide-surface-100 dark:divide-surface-800/70',
              ]"
              :style="contentStyle"
              aria-label="Files"
            >
              <li
                v-for="entry in rows as FileEntry[]"
                :key="entry.path"
                class="group flex items-center transition-colors hover:bg-surface-100 dark:hover:bg-surface-800"
                :class="
                  selectedPath === entry.path
                    ? 'bg-primary-50 dark:bg-primary-500/10'
                    : ''
                "
                :style="virtualized ? { height: `${ROW_HEIGHT}px` } : undefined"
                @contextmenu.prevent="emit('context', $event, entry)"
              >
                <span
                  v-if="selectable"
                  data-check
                  class="flex shrink-0 items-center pl-3"
                  @click.capture="onCheckClick($event, rowIndex(entry))"
                  @click.stop
                >
                  <Checkbox
                    :model-value="selectedPaths.has(entry.path)"
                    binary
                    :tabindex="-1"
                    :aria-label="`Select ${entry.name}`"
                    @update:model-value="emit('toggle', entry)"
                  />
                </span>
                <button
                  type="button"
                  :data-row="rowIndex(entry)"
                  :tabindex="
                    rowIndex(entry) === tabStop(rows as FileEntry[]) ? 0 : -1
                  "
                  :aria-current="
                    selectedPath === entry.path ? 'true' : undefined
                  "
                  class="flex w-full min-w-0 items-center gap-2 px-3 py-2 text-left text-sm transition-colors focus-visible:ring-2 focus-visible:ring-primary-500/35 focus-visible:outline-none focus-visible:ring-inset"
                  :class="
                    selectedPath === entry.path
                      ? 'text-primary-700 dark:text-primary-200'
                      : ''
                  "
                  :aria-label="
                    entry.isDir ? `Open ${entry.name}` : `Select ${entry.name}`
                  "
                  :title="entry.path"
                  @click="
                    entry.isDir ? emit('open', entry) : emit('select', entry)
                  "
                  @dblclick="emit('open', entry)"
                  @focus="setActive(rowIndex(entry))"
                  @keydown="onKeydown($event, rowIndex(entry))"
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
                        : 'text-surface-400 group-hover:text-surface-600 dark:group-hover:text-surface-300'
                    "
                  />
                  <span
                    class="min-w-0 flex-1 truncate text-surface-700 dark:text-surface-200"
                    :class="entry.name.startsWith('.') ? 'opacity-70' : ''"
                    :title="entry.name"
                  >
                    {{ entry.name }}
                  </span>
                  <span
                    v-if="showMode"
                    class="w-24 shrink-0 truncate font-mono text-xs text-surface-400 @max-2xl:hidden"
                  >
                    {{ entry.mode ?? "" }}
                  </span>
                  <span
                    v-if="showOwner"
                    class="w-28 shrink-0 truncate text-xs text-surface-400 @max-2xl:hidden"
                    :title="ownerLabel(entry)"
                  >
                    {{ ownerLabel(entry) }}
                  </span>
                  <span
                    class="w-32 shrink-0 text-right text-xs whitespace-nowrap text-surface-400 tabular-nums @max-sm:hidden"
                  >
                    {{ entry.modTime ? formatDate(entry.modTime) : "" }}
                  </span>
                  <span
                    class="w-16 shrink-0 text-right text-xs whitespace-nowrap text-surface-400 tabular-nums"
                  >
                    {{ entry.isDir ? "" : formatBytes(entry.size) }}
                  </span>
                </button>
              </li>
            </ul>
          </template>
        </VirtualScroller>
      </div>
    </template>
  </div>
</template>
