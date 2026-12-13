<script setup lang="ts">
import Button from "primevue/button";
import Checkbox from "primevue/checkbox";
import Menu from "primevue/menu";
import type { MenuItem } from "primevue/menuitem";
import { computed, ref, useTemplateRef } from "vue";
import { useElementSize } from "@vueuse/core";
import AppIcon from "@/components/AppIcon.vue";

const props = defineProps<{
  count: number;
  allSelected: boolean;
  someSelected: boolean;
  canMove: boolean;
  canCopy: boolean;
  canChmod: boolean;
  canArchive: boolean;
  canDelete: boolean;
  busy: boolean;
  // The other pane's folder in dual-pane mode.
  peerPath?: string;
}>();

const emit = defineEmits<{
  "toggle-all": [];
  clear: [];
  move: [];
  copy: [];
  "move-to-peer": [];
  "copy-to-peer": [];
  chmod: [];
  archive: [];
  delete: [];
}>();

interface BarAction {
  key: string;
  label: string;
  icon: string;
  title: string;
  // About the button's rendered width, to tell whether the row has room.
  width: number;
  run: () => void;
}

const actions = computed<BarAction[]>(() => {
  const peer = props.peerPath;
  const list: (BarAction | false)[] = [
    props.canArchive && {
      key: "archive",
      label: "Download zip",
      icon: "file-archive",
      title: "Download selected as zip",
      width: 136,
      run: () => emit("archive"),
    },
    props.canMove && {
      key: "move",
      label: "Move",
      icon: "folder-input",
      title: "Move selected items",
      width: 84,
      run: () => emit("move"),
    },
    props.canCopy && {
      key: "copy",
      label: "Copy",
      icon: "copy",
      title: "Copy selected items",
      width: 82,
      run: () => emit("copy"),
    },
    Boolean(peer) &&
      props.canCopy && {
        key: "copy-to-peer",
        label: "Copy to other pane",
        icon: "copy-plus",
        title: `Copy to ${peer}`,
        width: 170,
        run: () => emit("copy-to-peer"),
      },
    Boolean(peer) &&
      props.canMove && {
        key: "move-to-peer",
        label: "Move to other pane",
        icon: "arrow-right-left",
        title: `Move to ${peer}`,
        width: 174,
        run: () => emit("move-to-peer"),
      },
    props.canChmod && {
      key: "chmod",
      label: "Permissions",
      icon: "shield",
      title: "Change permissions of selected items",
      width: 124,
      run: () => emit("chmod"),
    },
  ];
  return list.filter((a): a is BarAction => Boolean(a));
});

// The select-all box, the count, Delete and Clear always stay in the row; the
// other actions fold into "More" when the measured bar has no room for them.
const FIXED_WIDTH = 330;
const GAP = 8;
const bar = useTemplateRef<HTMLElement>("bar");
const { width } = useElementSize(bar);
const folded = computed(() => {
  if (width.value <= 0 || !actions.value.length) return false;
  const need = actions.value.reduce((sum, a) => sum + a.width + GAP, 0);
  return width.value < FIXED_WIDTH + need;
});

const more = ref<InstanceType<typeof Menu> | null>(null);
const moreItems = computed<MenuItem[]>(() =>
  actions.value.map((a) => ({
    label: a.label,
    icon: a.icon,
    disabled: props.busy,
    command: a.run,
  })),
);
</script>

<template>
  <div
    ref="bar"
    class="flex flex-wrap items-center gap-2 border-b border-primary-200 bg-primary-50/70 px-3 py-2 dark:border-primary-800 dark:bg-primary-950/40"
    role="region"
    aria-label="Selection actions"
  >
    <span class="flex items-center gap-2 pl-0.5">
      <Checkbox
        :model-value="allSelected"
        :indeterminate="someSelected && !allSelected"
        binary
        aria-label="Select all items"
        @update:model-value="emit('toggle-all')"
      />
    </span>
    <span
      class="text-sm font-medium whitespace-nowrap text-primary-700 dark:text-primary-200"
      aria-live="polite"
    >
      {{ count }} selected
    </span>

    <span
      class="mx-0.5 h-5 w-px bg-primary-200 dark:bg-primary-800"
      aria-hidden="true"
    />

    <template v-if="!folded">
      <Button
        v-for="a in actions"
        :key="a.key"
        type="button"
        severity="secondary"
        class="h-9"
        :disabled="busy"
        :title="a.title"
        @click="a.run"
      >
        <AppIcon :icon="{ type: 'lucide', value: a.icon }" :size="15" />
        {{ a.label }}
      </Button>
    </template>
    <template v-else>
      <Button
        type="button"
        severity="secondary"
        class="h-9"
        aria-label="More selection actions"
        aria-haspopup="true"
        title="Download, move, copy and permissions"
        :disabled="busy"
        @click="more?.toggle($event)"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'ellipsis' }" :size="15" />
        More
      </Button>
      <Menu ref="more" :model="moreItems" popup>
        <template #itemicon="{ item }">
          <AppIcon
            v-if="typeof item.icon === 'string'"
            :icon="{ type: 'lucide', value: item.icon }"
            :size="14"
            class="mr-2 shrink-0"
          />
        </template>
      </Menu>
    </template>
    <Button
      v-if="canDelete"
      type="button"
      severity="danger"
      outlined
      class="h-9"
      :disabled="busy"
      title="Delete selected items"
      @click="emit('delete')"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'trash-2' }" :size="15" />
      Delete
    </Button>

    <Button
      type="button"
      severity="secondary"
      text
      class="ml-auto h-9"
      :disabled="busy"
      title="Clear selection"
      @click="emit('clear')"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'x' }" :size="15" />
      Clear
    </Button>
  </div>
</template>
