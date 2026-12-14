<script setup lang="ts">
import { computed, nextTick, ref, toRef, watch } from "vue";
import { useElementSize } from "@vueuse/core";
import VirtualScroller from "primevue/virtualscroller";
import SkeletonList from "@/components/SkeletonList.vue";
import { useSlowFlag } from "@/composables/useSlowFlag";
import PanelError from "../shared/PanelError.vue";
import type { FileEntry } from "@/types/projection";
import type { FileSortKey } from "./fileTypes";
import FileEntryRow from "./FileEntryRow.vue";
import FileListHeader from "./FileListHeader.vue";
import FileEmptyState from "./FileEmptyState.vue";
import { useListKeyboard } from "./composables/useListKeyboard";
import { useFileColumns } from "./composables/useFileColumns";
import { useFileDrag } from "./composables/useFileDrag";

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
    // Where a file downloads from, for dragging it out to the desktop.
    downloadUrl?: (entry: FileEntry) => string | undefined;
    // Whether entries dropped on a folder row move into it.
    canMove?: boolean;
    dragScope?: string;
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
    downloadUrl: undefined,
    canMove: false,
    dragScope: "",
  },
);
const slowLoad = useSlowFlag(() => props.loading);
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
  "move-into": [paths: string[], folder: FileEntry];
}>();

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
const { width: listWidth } = useElementSize(root);
const cols = useFileColumns(toRef(props, "entries"), listWidth);
const drag = useFileDrag({
  scope: () => props.dragScope,
  selectedPaths: () => props.selectedPaths,
  downloadUrl: (e) => props.downloadUrl?.(e),
  canMove: () => props.canMove,
  moveInto: (paths, folder) => emit("move-into", paths, folder),
});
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
  return root.value?.querySelector<HTMLElement>(
    `[role="row"][data-row="${index}"]`,
  );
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
    case "focus": {
      void focusRow(action.index);
      // The current file follows the arrows; a folder only takes focus, as
      // selecting one would open it.
      const entry = props.entries[action.index];
      if (entry && !entry.isDir && entry.path !== props.selectedPath)
        emit("select", entry);
      break;
    }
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
// With no rows, focus holds on the list itself so the pane's keys (Alt+←,
// F7, …) keep working instead of falling to the page.
function focusEntry(path?: string): void {
  if (!props.entries.length) {
    root.value?.focus({ preventScroll: true });
    return;
  }
  void focusRow(path ? (indexOf.value.get(path) ?? 0) : 0);
}

// After a dialog opened from the list closes, focus returns to the active row
// (the next one when the row it was opened on is gone).
function focusActive(): void {
  if (props.entries.length) void focusRow(active.value);
  else root.value?.focus({ preventScroll: true });
}

defineExpose({ focusEntry, focusActive });

function onRowClick(event: MouseEvent, entry: FileEntry): void {
  const index = rowIndex(entry);
  if (props.selectable && (event.ctrlKey || event.metaKey)) {
    emit("toggle", entry);
    return;
  }
  if (props.selectable && event.shiftKey) {
    emit("select-range", keyboard.rangeTo(index));
    return;
  }
  // A plain click anchors the next Shift-click range, as Space does.
  keyboard.handle(new KeyboardEvent("keydown", { key: " " }), index);
  if (entry.isDir) emit("open", entry);
  else emit("select", entry);
}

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
  <div
    ref="root"
    tabindex="-1"
    class="flex h-full min-h-0 flex-col outline-none"
    :style="{ '--file-cols': cols.template.value }"
  >
    <p
      v-if="loading"
      role="status"
      class="px-4 text-xs text-muted-color empty:hidden"
      :class="slowLoad ? 'pt-3' : ''"
      data-test="file-list-slow"
    >
      <template v-if="slowLoad"
        >Still waiting for the server. Some take a few seconds to
        connect.</template
      >
    </p>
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
    <div
      v-else
      role="grid"
      aria-label="Files"
      :aria-rowcount="entries.length + 1"
      :aria-multiselectable="selectable || undefined"
      class="flex min-h-0 flex-1 flex-col overflow-x-auto select-none"
    >
      <FileListHeader
        :columns="cols.columns.value"
        :sort-key="sortKey"
        :sort-dir="sortDir"
        :selectable="selectable"
        :all-selected="allSelected"
        :some-selected="someSelected"
        @sort="emit('sort', $event)"
        @toggle-all="emit('toggle-all')"
        @resize="cols.resize"
        @move="cols.move"
      />
      <VirtualScroller
        ref="scroller"
        :items="entries"
        :item-size="ROW_HEIGHT"
        :disabled="!virtualized"
        :tabindex="-1"
        scroll-height="100%"
        class="min-h-0 flex-1"
        @scroll-index-change="onScrollIndexChange"
      >
        <template
          #content="{ items: rows, styleClass, contentRef, contentStyle }"
        >
          <div
            :ref="contentRef"
            role="rowgroup"
            :class="styleClass"
            :style="contentStyle"
          >
            <FileEntryRow
              v-for="entry in rows as FileEntry[]"
              :key="entry.path"
              v-memo="[
                entry,
                rowIndex(entry),
                rowIndex(entry) === tabStop(rows as FileEntry[]),
                selectedPath === entry.path,
                selectedPaths.has(entry.path),
                selectable,
                drag.over.value === entry.path,
                drag.draggable(entry),
                cols.columns.value,
                virtualized,
              ]"
              :entry="entry"
              :index="rowIndex(entry)"
              :columns="cols.columns.value"
              :active="rowIndex(entry) === tabStop(rows as FileEntry[])"
              :current="selectedPath === entry.path"
              :checked="selectedPaths.has(entry.path)"
              :selectable="selectable"
              :drop-target="drag.over.value === entry.path"
              :draggable="drag.draggable(entry)"
              :height="virtualized ? ROW_HEIGHT : undefined"
              @activate="onRowClick($event, entry)"
              @open="emit('open', entry)"
              @focus="setActive(rowIndex(entry))"
              @keydown="onKeydown($event, rowIndex(entry))"
              @context="emit('context', $event, entry)"
              @check="onCheckClick($event, rowIndex(entry))"
              @toggle="emit('toggle', entry)"
              @dragstart="drag.start($event, entry)"
              @dragover="drag.enter($event, entry)"
              @dragleave="drag.leave(entry)"
              @drop="drag.drop($event, entry)"
            />
          </div>
        </template>
      </VirtualScroller>
    </div>
  </div>
</template>
