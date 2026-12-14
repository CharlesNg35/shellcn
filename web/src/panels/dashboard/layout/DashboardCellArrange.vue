<script setup lang="ts">
import { computed, nextTick, ref, type ComponentPublicInstance } from "vue";
import Button from "primevue/button";
import Menu from "primevue/menu";
import type { MenuItem } from "primevue/menuitem";
import AppIcon from "@/components/AppIcon.vue";
import { focusFirstMenuItem } from "@/lib/menuFirstItem";
import {
  MAX_ROWS,
  MAX_SPAN,
  MIN_ROWS,
  type MoveTarget,
} from "./dashboardLayout";

const props = defineProps<{
  cellKey: string;
  label: string;
  index: number;
  count: number;
  span: number;
  // The cell's height in rows, or undefined at its natural height.
  rows?: number;
  // Rows the cell occupies now, so "taller" from the natural height grows it.
  currentRows: () => number;
  hintId: string;
}>();

const emit = defineEmits<{
  move: [target: MoveTarget];
  resize: [size: { span?: number; rows?: number | null }];
}>();

const menu = ref<InstanceType<typeof Menu> | null>(null);
const trigger = ref<ComponentPublicInstance | null>(null);

// A menu opened from the keyboard starts on its first item (the APG menu
// button pattern).
let openedByKey = false;
function toggleMenu(event: MouseEvent): void {
  openedByKey = event.detail === 0;
  menu.value?.toggle(event);
}
function onMenuFocus(event: Event): void {
  if (!openedByKey) return;
  openedByKey = false;
  focusFirstMenuItem(event.target);
}

// The popup Menu leaves focus on <body> when it closes; give it back to the
// handle unless the user already moved it somewhere else.
async function restoreFocus(): Promise<void> {
  await nextTick();
  const active = document.activeElement;
  if (active && active !== document.body) return;
  (trigger.value?.$el as HTMLElement | undefined)?.focus();
}

function taller(): void {
  const rows = Math.min(MAX_ROWS, (props.rows ?? props.currentRows()) + 1);
  emit("resize", { rows });
}
function shorter(): void {
  const rows = Math.max(MIN_ROWS, (props.rows ?? props.currentRows()) - 1);
  emit("resize", { rows });
}

const items = computed<MenuItem[]>(() => [
  {
    label: "Move first",
    icon: "arrow-up-to-line",
    disabled: props.index === 0,
    command: () => emit("move", "first"),
  },
  {
    label: "Move earlier",
    icon: "arrow-up",
    disabled: props.index === 0,
    command: () => emit("move", "earlier"),
  },
  {
    label: "Move later",
    icon: "arrow-down",
    disabled: props.index === props.count - 1,
    command: () => emit("move", "later"),
  },
  {
    label: "Move last",
    icon: "arrow-down-to-line",
    disabled: props.index === props.count - 1,
    command: () => emit("move", "last"),
  },
  { separator: true },
  props.span >= MAX_SPAN
    ? {
        label: "Half width",
        icon: "minimize-2",
        command: () => emit("resize", { span: 1 }),
      }
    : {
        label: "Full width",
        icon: "maximize-2",
        command: () => emit("resize", { span: MAX_SPAN }),
      },
  {
    label: "Taller",
    icon: "unfold-vertical",
    disabled: props.rows === MAX_ROWS,
    command: taller,
  },
  {
    label: "Shorter",
    icon: "fold-vertical",
    disabled: props.rows === MIN_ROWS,
    command: shorter,
  },
  {
    label: "Natural height",
    icon: "rotate-ccw",
    disabled: props.rows === undefined,
    command: () => emit("resize", { rows: null }),
  },
]);

const KEYS: Record<string, () => void> = {
  ArrowUp: () => emit("move", "earlier"),
  ArrowLeft: () => emit("move", "earlier"),
  ArrowDown: () => emit("move", "later"),
  ArrowRight: () => emit("move", "later"),
  Home: () => emit("move", "first"),
  End: () => emit("move", "last"),
  "Shift+ArrowLeft": () => emit("resize", { span: 1 }),
  "Shift+ArrowRight": () => emit("resize", { span: MAX_SPAN }),
  "Shift+ArrowUp": shorter,
  "Shift+ArrowDown": taller,
};

function onKeydown(event: KeyboardEvent): void {
  if (event.altKey || event.ctrlKey || event.metaKey) return;
  const run = KEYS[event.shiftKey ? `Shift+${event.key}` : event.key];
  if (!run) return;
  event.preventDefault();
  run();
}
</script>

<template>
  <Button
    ref="trigger"
    type="button"
    size="small"
    severity="secondary"
    text
    class="cursor-grab active:cursor-grabbing"
    :aria-label="`Move or resize ${label}, position ${index + 1} of ${count}`"
    :aria-describedby="hintId"
    aria-haspopup="menu"
    title="Drag to move, or press for options"
    data-drag-handle
    :data-cell-key="cellKey"
    data-test="dashboard-cell-arrange"
    @keydown="onKeydown"
    @click="toggleMenu"
  >
    <template #icon>
      <AppIcon :icon="{ type: 'lucide', value: 'grip-vertical' }" :size="14" />
    </template>
  </Button>
  <Menu
    ref="menu"
    :model="items"
    popup
    @hide="restoreFocus"
    @focus="onMenuFocus"
  >
    <template #itemicon="{ item }">
      <AppIcon
        :icon="{ type: 'lucide', value: String(item.icon ?? 'dot') }"
        :size="14"
      />
    </template>
  </Menu>
</template>
