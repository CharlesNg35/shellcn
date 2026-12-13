<script setup lang="ts">
import Checkbox from "primevue/checkbox";
import AppIcon from "@/components/AppIcon.vue";
import type { FileEntry } from "@/types/projection";
import {
  entryIcon,
  formatBytes,
  formatDate,
  kindLabel,
  ownerLabel,
} from "./fileTypes";
import type { FileColumn } from "./composables/useFileColumns";

const props = defineProps<{
  entry: FileEntry;
  index: number;
  columns: FileColumn[];
  active: boolean;
  current: boolean;
  checked: boolean;
  selectable: boolean;
  dropTarget: boolean;
  draggable: boolean;
  height?: number;
}>();
const emit = defineEmits<{
  activate: [event: MouseEvent];
  open: [];
  focus: [];
  keydown: [event: KeyboardEvent];
  context: [event: MouseEvent];
  check: [event: MouseEvent];
  toggle: [];
  dragstart: [event: DragEvent];
  dragover: [event: DragEvent];
  dragleave: [];
  drop: [event: DragEvent];
}>();
</script>

<template>
  <div
    role="row"
    :data-row="props.index"
    :aria-rowindex="props.index + 2"
    :aria-selected="props.selectable ? props.checked : props.current"
    :aria-current="props.current ? 'true' : undefined"
    :aria-label="props.entry.name"
    :tabindex="props.active ? 0 : -1"
    :draggable="props.draggable"
    class="group grid cursor-default items-center border-b border-surface-100 text-sm outline-none select-none hover:bg-surface-100 focus-visible:ring-2 focus-visible:ring-primary-500/40 focus-visible:ring-inset dark:border-surface-800/70 dark:hover:bg-surface-800"
    :class="[
      props.current || props.checked
        ? 'bg-primary-50 text-primary-800 dark:bg-primary-500/10 dark:text-primary-100'
        : 'text-surface-700 dark:text-surface-200',
      props.dropTarget
        ? 'bg-primary-100 ring-2 ring-primary-400 ring-inset dark:bg-primary-500/20'
        : '',
    ]"
    :style="{
      gridTemplateColumns: 'var(--file-cols)',
      height: props.height ? `${props.height}px` : undefined,
    }"
    :title="
      props.entry.symlink
        ? `${props.entry.path} → ${props.entry.symlink}`
        : props.entry.path
    "
    @click="emit('activate', $event)"
    @dblclick="emit('open')"
    @focus="emit('focus')"
    @keydown="emit('keydown', $event)"
    @contextmenu.prevent="emit('context', $event)"
    @dragstart="emit('dragstart', $event)"
    @dragover="emit('dragover', $event)"
    @dragleave="emit('dragleave')"
    @drop="emit('drop', $event)"
  >
    <template v-for="col in props.columns" :key="col.key">
      <div
        v-if="col.key === 'name'"
        role="gridcell"
        class="flex min-w-0 items-center gap-2 py-1.5 pr-3"
        :class="props.selectable ? 'pl-2' : 'pl-3'"
      >
        <span
          v-if="props.selectable"
          data-check
          class="flex shrink-0 items-center"
          @click.capture="emit('check', $event)"
          @click.stop
          @dblclick.stop
        >
          <Checkbox
            :model-value="props.checked"
            binary
            :tabindex="-1"
            :aria-label="`Select ${props.entry.name}`"
            @update:model-value="emit('toggle')"
          />
        </span>
        <AppIcon
          :icon="{ type: 'lucide', value: entryIcon(props.entry) }"
          :size="16"
          class="shrink-0"
          :class="
            props.entry.isDir
              ? 'text-amber-500 dark:text-amber-400'
              : 'text-surface-400 group-hover:text-surface-600 dark:group-hover:text-surface-300'
          "
        />
        <span
          class="min-w-0 truncate"
          :class="props.entry.name.startsWith('.') ? 'opacity-70' : ''"
        >
          {{ props.entry.name }}
        </span>
        <span
          v-if="props.entry.symlink"
          class="min-w-0 shrink truncate text-xs text-surface-400"
        >
          → {{ props.entry.symlink }}
        </span>
      </div>
      <div
        v-else
        role="gridcell"
        class="truncate px-3 text-xs text-surface-500 tabular-nums dark:text-surface-400"
        :class="[
          col.align === 'end' ? 'text-right' : '',
          col.key === 'mode' ? 'font-mono' : '',
        ]"
      >
        <template v-if="col.key === 'kind'">{{
          kindLabel(props.entry)
        }}</template>
        <template v-else-if="col.key === 'mode'">{{
          props.entry.mode ?? ""
        }}</template>
        <template v-else-if="col.key === 'owner'">{{
          ownerLabel(props.entry)
        }}</template>
        <template v-else-if="col.key === 'modified'">{{
          props.entry.modTime ? formatDate(props.entry.modTime) : ""
        }}</template>
        <template v-else-if="col.key === 'size'">{{
          props.entry.isDir ? "" : formatBytes(props.entry.size)
        }}</template>
      </div>
    </template>
  </div>
</template>
