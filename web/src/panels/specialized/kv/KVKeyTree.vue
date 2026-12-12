<script setup lang="ts">
import { computed } from "vue";
import VirtualScroller from "primevue/virtualscroller";
import AppIcon from "@/components/AppIcon.vue";
import { keyLabel } from "../kvValue";
import type { KVRow } from "./types";

// Below this many rows the list renders in full (identical to a plain list and
// cheaper); above it PrimeVue's VirtualScroller keeps the mounted rows bounded.
const VIRTUAL_THRESHOLD = 200;
const ROW_HEIGHT = 32;

const props = defineProps<{
  rows: KVRow[];
  selectedKey?: string;
  isExpanded: (row: KVRow) => boolean;
}>();
const emit = defineEmits<{ activate: [row: KVRow] }>();

const virtualized = computed(() => props.rows.length > VIRTUAL_THRESHOLD);

function isSelected(row: KVRow): boolean {
  return row.entry !== undefined && row.entry.key === props.selectedKey;
}
</script>

<template>
  <div class="min-h-0 flex-1 overflow-y-auto p-2 text-sm" data-test="kv-tree">
    <VirtualScroller
      :items="rows"
      :item-size="ROW_HEIGHT"
      :disabled="!virtualized"
      scroll-height="100%"
      class="h-full"
    >
      <template
        #content="{ items: visible, styleClass, contentRef, contentStyle }"
      >
        <div
          :ref="contentRef"
          :class="styleClass"
          :style="contentStyle"
          role="tree"
          aria-label="Keys"
        >
          <button
            v-for="row in visible as KVRow[]"
            :key="row.id"
            type="button"
            role="treeitem"
            data-test="kv-row"
            :aria-level="row.depth + 1"
            :aria-expanded="row.folder ? isExpanded(row) : undefined"
            :aria-selected="row.entry ? isSelected(row) : undefined"
            :title="
              row.folder ? row.folder.prefix : row.entry && keyLabel(row.entry)
            "
            class="flex w-full cursor-pointer items-center gap-1.5 rounded-md pr-2 text-left transition-colors hover:bg-surface-100 dark:hover:bg-surface-800"
            :class="
              isSelected(row)
                ? 'bg-primary-50 text-primary-700 dark:bg-primary-500/10 dark:text-primary-200'
                : 'text-surface-700 dark:text-surface-200'
            "
            :style="{
              height: `${ROW_HEIGHT}px`,
              paddingLeft: `${row.depth * 12 + 4}px`,
            }"
            @click="emit('activate', row)"
          >
            <AppIcon
              :icon="{
                type: 'lucide',
                value: isExpanded(row) ? 'chevron-down' : 'chevron-right',
              }"
              :size="14"
              class="shrink-0 text-surface-400"
              :class="{ invisible: !row.folder }"
            />
            <AppIcon
              v-if="row.folder"
              :icon="{ type: 'lucide', value: 'folder' }"
              :size="14"
              class="shrink-0 text-amber-500"
            />
            <AppIcon
              v-else
              :icon="{ type: 'lucide', value: 'key-round' }"
              :size="13"
              class="shrink-0 text-surface-400"
            />
            <span class="min-w-0 flex-1 truncate">{{ row.label }}</span>
            <span
              v-if="row.folder"
              class="shrink-0 text-xs text-surface-400 tabular-nums"
              >{{ row.folder.count }}</span
            >
            <span
              v-else-if="row.entry?.type"
              class="shrink-0 rounded bg-surface-100 px-1 py-0.5 text-[10px] font-medium tracking-wide text-surface-500 uppercase dark:bg-surface-800 dark:text-surface-400"
              >{{ row.entry.type }}</span
            >
          </button>
        </div>
      </template>
    </VirtualScroller>
  </div>
</template>
