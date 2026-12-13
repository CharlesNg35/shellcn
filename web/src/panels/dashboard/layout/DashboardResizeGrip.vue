<script setup lang="ts">
import { ref } from "vue";
import AppIcon from "@/components/AppIcon.vue";
import { MAX_ROWS, MAX_SPAN, MIN_ROWS, ROW_REM } from "./dashboardLayout";

// A pointer grip in the cell's corner. It snaps the width to whole columns and
// the height to whole rows while dragging; the keyboard reaches the same sizes
// through the cell's arrange button, so the grip is hidden from assistive tech.
const props = defineProps<{
  columns: number;
  span: number;
}>();

const emit = defineEmits<{
  resize: [size: { span?: number; rows?: number }];
}>();

interface Drag {
  pointerId: number;
  x: number;
  y: number;
  width: number;
  height: number;
  column: number;
  rowPx: number;
  span: number;
  rows: number;
}

const drag = ref<Drag | null>(null);

function remPx(): number {
  return parseFloat(getComputedStyle(document.documentElement).fontSize) || 16;
}

function onPointerDown(event: PointerEvent): void {
  if (event.button !== 0) return;
  const handle = event.currentTarget as HTMLElement;
  const cell = handle.closest<HTMLElement>("[data-test=dashboard-cell]");
  const grid = handle.closest<HTMLElement>("[data-dashboard-grid]");
  if (!cell || !grid) return;
  event.preventDefault();
  handle.setPointerCapture(event.pointerId);
  const box = cell.getBoundingClientRect();
  const gap = parseFloat(getComputedStyle(grid).columnGap) || 0;
  const rowPx = ROW_REM * remPx();
  drag.value = {
    pointerId: event.pointerId,
    x: event.clientX,
    y: event.clientY,
    width: box.width,
    height: box.height,
    column: (grid.clientWidth - gap * (props.columns - 1)) / props.columns,
    rowPx,
    span: props.span,
    rows: Math.round(box.height / rowPx),
  };
}

function onPointerMove(event: PointerEvent): void {
  const d = drag.value;
  if (!d || event.pointerId !== d.pointerId) return;
  const width = d.width + event.clientX - d.x;
  const height = d.height + event.clientY - d.y;
  const span =
    props.columns > 1
      ? Math.min(MAX_SPAN, Math.max(1, Math.round(width / d.column)))
      : d.span;
  const rows = Math.min(
    MAX_ROWS,
    Math.max(MIN_ROWS, Math.round(height / d.rowPx)),
  );
  if (span === d.span && rows === d.rows) return;
  d.span = span;
  d.rows = rows;
  emit("resize", { span, rows });
}

function onPointerUp(event: PointerEvent): void {
  if (drag.value?.pointerId === event.pointerId) drag.value = null;
}
</script>

<template>
  <div
    aria-hidden="true"
    class="absolute right-0 bottom-0 z-10 flex size-5 cursor-nwse-resize touch-none items-end justify-end p-0.5 text-surface-400 hover:text-primary-500"
    :class="drag ? 'text-primary-500' : ''"
    data-test="dashboard-cell-resize"
    @pointerdown="onPointerDown"
    @pointermove="onPointerMove"
    @pointerup="onPointerUp"
    @pointercancel="onPointerUp"
  >
    <AppIcon :icon="{ type: 'lucide', value: 'move-diagonal-2' }" :size="12" />
  </div>
</template>
