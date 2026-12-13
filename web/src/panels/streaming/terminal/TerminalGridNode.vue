<script setup lang="ts">
import { computed, ref } from "vue";
import type { ComponentPublicInstance } from "vue";
import { useElementSize } from "@vueuse/core";
import Splitter from "primevue/splitter";
import type { SplitterResizeEndEvent } from "primevue/splitter";
import SplitterPanel from "primevue/splitterpanel";
import type { TerminalGridLayoutNode } from "./gridLayout";
import { DropSide, PANE_DRAG_TYPE } from "./workspace";
import { endLayoutDrag, touchLayoutDrag } from "@/lib/layoutDrag";

defineOptions({ name: "TerminalGridNode" });

// Renders only the split structure and an empty host per pane. The terminals
// themselves live flat in the grid panel and are teleported into these hosts, so
// re-shaping the tree never remounts a running terminal.
const props = defineProps<{
  node: TerminalGridLayoutNode;
  activePaneId: string;
  splitSizes: Record<string, number[]>;
  paneTitles: Record<string, string>;
  registerHost: (paneId: string, el: HTMLElement | null) => void;
  // A leaf at the root is the only pane on screen, so it needs no focus ring.
  nested?: boolean;
  // Every pane of the tab receives typed input.
  broadcasting?: boolean;
}>();

const emit = defineEmits<{
  focus: [paneId: string];
  resize: [splitId: string, sizes: number[]];
  move: [paneId: string, targetId: string, side: DropSide];
}>();

const BROADCAST_FRAME =
  "after:ring-amber-500 after:ring-inset before:pointer-events-none before:absolute before:inset-0 before:z-30 before:bg-amber-400/[0.06] before:content-[''] dark:after:ring-amber-400";

// Broadcast frames every receiving pane in amber (thicker on the active one)
// so nobody types into many shells by mistake; otherwise the active pane of a
// split gets the focus ring.
function paneFrame(paneId: string): string {
  const active = paneId === props.activePaneId;
  if (props.broadcasting) {
    return `${BROADCAST_FRAME} ${active ? "after:ring-[3px]" : "after:ring-2"}`;
  }
  if (!props.nested) return "";
  return active
    ? "after:ring-2 after:ring-primary-500 after:ring-inset dark:after:ring-primary-400"
    : "after:ring-1 after:ring-surface-200 after:ring-inset dark:after:ring-surface-800";
}

function evenSizes(count: number): number[] {
  const size = Number((100 / count).toFixed(4));
  const sizes = Array.from({ length: count }, () => size);
  sizes[count - 1] = Number((100 - size * (count - 1)).toFixed(4));
  return sizes;
}

function savedSizes(splitId: string, count: number): number[] {
  const sizes = props.splitSizes[splitId];
  if (!sizes || sizes.length !== count) return evenSizes(count);
  const total = sizes.reduce((sum, size) => sum + size, 0);
  if (total <= 0) return evenSizes(count);
  return sizes.map((size) => Number(((size / total) * 100).toFixed(4)));
}

function panelSize(splitId: string, index: number, count: number): number {
  return savedSizes(splitId, count)[index] ?? 100 / count;
}

function resizeSizes(event: SplitterResizeEndEvent, count: number): number[] {
  return event.sizes.length === count ? event.sizes : evenSizes(count);
}

const splitter = ref<ComponentPublicInstance | null>(null);
const { width, height } = useElementSize(splitter);

// `min-size` is a percentage, so a fixed floor (20rem across, 10rem down) has to
// be re-expressed against the measured splitter; without it panes shrink to a few
// unusable terminal columns. The per-pane cap keeps every child satisfiable.
const minPaneSize = computed(() => {
  if (props.node.type !== "split") return 12;
  const vertical = props.node.direction === "vertical";
  const extent = vertical ? height.value : width.value;
  if (extent <= 0) return 12;
  const floorPx = vertical ? 110 : 200;
  const cap = Math.floor(80 / props.node.children.length);
  return Math.min(cap, Math.max(12, Math.round((floorPx / extent) * 100)));
});

function structureKey(node: TerminalGridLayoutNode): string {
  if (node.type === "leaf") return node.id;
  return `${node.id}:${node.children.map((child) => structureKey(child)).join("|")}`;
}

function hostRef(el: Element | ComponentPublicInstance | null): void {
  props.registerHost(props.node.id, el instanceof HTMLElement ? el : null);
}

// A pane header dragged onto another pane docks beside it, on the side of the
// pane the pointer is nearest to.
const dropSide = ref<DropSide | null>(null);

function sideAt(event: DragEvent): DropSide {
  const rect = (event.currentTarget as HTMLElement).getBoundingClientRect();
  const x = (event.clientX - rect.left) / Math.max(1, rect.width) - 0.5;
  const y = (event.clientY - rect.top) / Math.max(1, rect.height) - 0.5;
  if (Math.abs(x) >= Math.abs(y)) return x < 0 ? DropSide.Left : DropSide.Right;
  return y < 0 ? DropSide.Top : DropSide.Bottom;
}

function draggingPane(event: DragEvent): boolean {
  return event.dataTransfer?.types.includes(PANE_DRAG_TYPE) ?? false;
}

function onDragStart(event: DragEvent): void {
  const header = (event.target as HTMLElement | null)?.closest?.(
    "[data-pane-drag-handle]",
  );
  if (!header || !event.dataTransfer) return;
  event.dataTransfer.setData(PANE_DRAG_TYPE, props.node.id);
  event.dataTransfer.effectAllowed = "move";
}

function onDragOver(event: DragEvent): void {
  if (!draggingPane(event)) return;
  event.preventDefault();
  if (event.dataTransfer) event.dataTransfer.dropEffect = "move";
  dropSide.value = sideAt(event);
}

function onDragLeave(event: DragEvent): void {
  const next = event.relatedTarget as Node | null;
  if (!next || !(event.currentTarget as HTMLElement).contains(next)) {
    dropSide.value = null;
  }
}

function onDrop(event: DragEvent): void {
  const side = dropSide.value;
  dropSide.value = null;
  const paneId = event.dataTransfer?.getData(PANE_DRAG_TYPE);
  if (!paneId || !side) return;
  event.preventDefault();
  if (paneId !== props.node.id) emit("move", paneId, props.node.id, side);
}

const dropClass: Record<DropSide, string> = {
  left: "inset-y-0 left-0 w-1/2",
  right: "inset-y-0 right-0 w-1/2",
  top: "inset-x-0 top-0 h-1/2",
  bottom: "inset-x-0 bottom-0 h-1/2",
};
</script>

<template>
  <Splitter
    v-if="node.type === 'split'"
    :key="structureKey(node)"
    ref="splitter"
    class="h-full min-h-0 min-w-0"
    :data-terminal-grid-split="node.direction"
    :layout="node.direction === 'vertical' ? 'vertical' : 'horizontal'"
    @resizestart="touchLayoutDrag()"
    @resize="touchLayoutDrag()"
    @resizeend="
      endLayoutDrag();
      emit('resize', node.id, resizeSizes($event, node.children.length));
    "
  >
    <SplitterPanel
      v-for="(child, index) in node.children"
      :key="child.id"
      :size="panelSize(node.id, index, node.children.length)"
      :min-size="minPaneSize"
      class="min-h-0 min-w-0"
      :style="{ flexGrow: panelSize(node.id, index, node.children.length) }"
      :data-terminal-grid-panel-size="
        panelSize(node.id, index, node.children.length)
      "
    >
      <TerminalGridNode
        :node="child"
        :active-pane-id="activePaneId"
        :split-sizes="splitSizes"
        :pane-titles="paneTitles"
        :register-host="registerHost"
        :broadcasting="broadcasting"
        nested
        @focus="emit('focus', $event)"
        @resize="(splitId, sizes) => emit('resize', splitId, sizes)"
        @move="(paneId, targetId, side) => emit('move', paneId, targetId, side)"
      />
    </SplitterPanel>
  </Splitter>

  <section
    v-else
    :ref="hostRef"
    data-terminal-grid-pane
    :data-pane-id="node.id"
    role="region"
    :aria-label="`${paneTitles[node.id] ?? 'Terminal'}${
      node.id === activePaneId ? ' (active)' : ''
    }`"
    class="relative h-full min-h-0 min-w-0 overflow-hidden bg-surface-0 after:pointer-events-none after:absolute after:inset-0 after:z-30 after:content-[''] dark:bg-surface-950"
    :class="paneFrame(node.id)"
    @focusin="emit('focus', node.id)"
    @pointerdown="emit('focus', node.id)"
    @dragstart="onDragStart"
    @dragover="onDragOver"
    @dragleave="onDragLeave"
    @drop="onDrop"
  >
    <div
      v-if="dropSide"
      class="pointer-events-none absolute z-40 rounded-sm border-2 border-primary-500 bg-primary-500/20"
      :class="dropClass[dropSide]"
      data-test="terminal-drop-target"
      aria-hidden="true"
    />
  </section>
</template>
