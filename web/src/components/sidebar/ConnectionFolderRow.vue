<script setup lang="ts">
import Button from "primevue/button";
import AppIcon from "../AppIcon.vue";
import type { ConnectionFolderNode } from "../connectionTree";
import type { FolderColor } from "@/types/projection";

const props = defineProps<{
  folder: ConnectionFolderNode;
  count: number;
  expanded: boolean;
  collapsed?: boolean;
  dragging?: boolean;
  highlighted?: boolean;
}>();

const emit = defineEmits<{
  toggle: [folderId: string];
  reveal: [folderId: string];
  menu: [event: MouseEvent, folder: ConnectionFolderNode];
}>();

const colorClasses: Record<FolderColor, string> = {
  slate: "text-slate-500",
  blue: "text-blue-500",
  teal: "text-teal-500",
  emerald: "text-emerald-500",
  amber: "text-amber-500",
  rose: "text-rose-500",
  violet: "text-violet-500",
  cyan: "text-cyan-500",
};

function iconClass(): string {
  return colorClasses[props.folder.color] ?? colorClasses.slate;
}
</script>

<template>
  <div
    v-if="collapsed"
    class="connection-sidebar-drag-item mx-auto flex h-10 w-10 items-center justify-center rounded-md"
    :data-folder-id="folder.id"
    :data-folder-row-id="folder.id"
  >
    <Button
      v-tooltip.right="`${folder.name} · ${count} connections`"
      text
      rounded
      severity="secondary"
      class="relative h-9 w-9 p-0"
      :class="iconClass()"
      :aria-label="`Open folder ${folder.name}`"
      tabindex="-1"
      @click="emit('reveal', folder.id)"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'folder' }" :size="16" />
      <span
        v-if="count"
        class="absolute -right-0.5 -bottom-0.5 min-w-4 rounded-full bg-surface-200 px-1 text-center text-[10px] leading-4 font-medium text-surface-600 dark:bg-surface-700 dark:text-surface-200"
        aria-hidden="true"
      >
        {{ count }}
      </span>
    </Button>
  </div>

  <div
    v-else
    class="connection-sidebar-drag-item group mx-1 flex h-10 w-[calc(100%-0.5rem)] items-center gap-2.5 overflow-hidden rounded-md px-2 text-sm transition-colors"
    :data-folder-id="folder.id"
    :data-folder-row-id="folder.id"
    :class="[
      !dragging && 'hover:bg-surface-100 dark:hover:bg-surface-800',
      highlighted && 'bg-surface-100 dark:bg-surface-800',
    ]"
    @contextmenu.prevent="emit('menu', $event, folder)"
  >
    <span
      class="shrink-0 rounded p-0.5"
      :class="iconClass()"
      aria-hidden="true"
    >
      <AppIcon
        :icon="{ type: 'lucide', value: expanded ? 'folder-open' : 'folder' }"
        :size="16"
      />
    </span>
    <button
      type="button"
      tabindex="-1"
      class="flex min-w-0 flex-1 flex-col overflow-hidden rounded text-left font-medium text-surface-800 focus-visible:ring-2 focus-visible:ring-primary-500/40 focus-visible:outline-none dark:text-surface-100"
      :title="folder.name"
      :aria-label="`${expanded ? 'Collapse' : 'Expand'} ${folder.name}`"
      :aria-expanded="expanded"
      @click="emit('toggle', folder.id)"
    >
      <span class="block max-w-full truncate">{{ folder.name }}</span>
    </button>
    <span
      class="min-w-5 shrink-0 text-right text-xs text-muted-color"
      aria-hidden="true"
    >
      {{ count }}
    </span>
    <Button
      text
      rounded
      severity="secondary"
      size="small"
      class="m-0 -mr-2.25 h-7 w-7 shrink-0 justify-center p-0 opacity-70 transition-opacity group-hover:opacity-100"
      title="Folder actions"
      aria-label="Folder actions"
      tabindex="-1"
      aria-haspopup="true"
      @click.stop="emit('menu', $event, folder)"
    >
      <AppIcon
        :icon="{ type: 'lucide', value: 'ellipsis-vertical' }"
        :size="15"
      />
    </Button>
  </div>
</template>
