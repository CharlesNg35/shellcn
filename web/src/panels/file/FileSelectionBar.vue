<script setup lang="ts">
import Button from "primevue/button";
import Checkbox from "primevue/checkbox";
import Menu from "primevue/menu";
import type { MenuItem } from "primevue/menuitem";
import { computed, reactive, ref, useTemplateRef } from "vue";
import { useElementSize } from "@vueuse/core";
import AppIcon from "@/components/AppIcon.vue";
import { inlineCount } from "./actionFit";

// Absent "to peer" flags fall back to Move and Copy, so they default to
// undefined rather than Vue's false for booleans.
const props = withDefaults(
  defineProps<{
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
    // Whether the selection can go to the other pane, when that differs from
    // moving or copying within this one (the other pane is another connection).
    canMoveToPeer?: boolean;
    canCopyToPeer?: boolean;
  }>(),
  { peerPath: undefined, canMoveToPeer: undefined, canCopyToPeer: undefined },
);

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
    props.canArchive && {
      key: "archive",
      label: "Download zip",
      icon: "file-archive",
      title: "Download selected as zip",
      width: 136,
      run: () => emit("archive"),
    },
    Boolean(peer) &&
      (props.canCopyToPeer ?? props.canCopy) && {
        key: "copy-to-peer",
        label: "Copy to other pane",
        icon: "copy-plus",
        title: `Copy to ${peer}`,
        width: 170,
        run: () => emit("copy-to-peer"),
      },
    Boolean(peer) &&
      (props.canMoveToPeer ?? props.canMove) && {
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
// other actions stay inline while they fit, Move and Copy first, and the
// rest fold into "More", from the end. Each control's rendered width is measured once it has been
// shown; until then its estimate stands in.
const GAP = 8;
const MORE_WIDTH = 92;
const LEAD_WIDTH = 120;
const DELETE_WIDTH = 88;
const CLEAR_WIDTH = 76;
const bar = useTemplateRef<HTMLElement>("bar");
const { width } = useElementSize(bar);
const measured = reactive(new Map<string, number>());

function measure(key: string, el: unknown): void {
  const root =
    el instanceof HTMLElement ? el : (el as { $el?: HTMLElement } | null)?.$el;
  const w = root?.offsetWidth ?? 0;
  if (w > 0 && measured.get(key) !== w) measured.set(key, w);
}

const shown = computed(() => {
  const all = actions.value;
  // Unmeasured (0, or NaN where there is no layout): show everything.
  if (!(width.value > 0)) return all.length;
  return inlineCount({
    // useElementSize reports the content box, inside the bar's padding.
    room: width.value,
    fixed:
      (measured.get("lead") ?? LEAD_WIDTH) +
      (props.canDelete ? (measured.get("delete") ?? DELETE_WIDTH) + GAP : 0) +
      (measured.get("clear") ?? CLEAR_WIDTH) +
      GAP,
    widths: all.map((a) => measured.get(a.key) ?? a.width),
    more: measured.get("more") ?? MORE_WIDTH,
    gap: GAP,
  });
});
const inline = computed(() => actions.value.slice(0, shown.value));
const folded = computed(() => actions.value.slice(shown.value));

const more = ref<InstanceType<typeof Menu> | null>(null);
const moreItems = computed<MenuItem[]>(() =>
  folded.value.map((a) => ({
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
    <span
      :ref="(el) => measure('lead', el)"
      class="flex items-center gap-2 pl-0.5"
    >
      <Checkbox
        :model-value="allSelected"
        :indeterminate="someSelected && !allSelected"
        binary
        aria-label="Select all items"
        @update:model-value="emit('toggle-all')"
      />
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
    </span>

    <Button
      v-for="a in inline"
      :key="a.key"
      :ref="(el) => measure(a.key, el)"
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
    <template v-if="folded.length">
      <Button
        :ref="(el) => measure('more', el)"
        type="button"
        severity="secondary"
        class="h-9"
        aria-label="More selection actions"
        aria-haspopup="true"
        :title="folded.map((a) => a.label).join(', ')"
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
      :ref="(el) => measure('delete', el)"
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
      :ref="(el) => measure('clear', el)"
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
