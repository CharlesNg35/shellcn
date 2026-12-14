<script setup lang="ts">
import { onBeforeUnmount } from "vue";

// A keyboard-operable resize separator for one column header: drag to resize
// live, Arrow keys step by 16px (Shift: 64px), double-click or Enter auto-fits.
const props = defineProps<{ label: string; width: number; min: number }>();
const emit = defineEmits<{ resize: [px: number]; autofit: [] }>();

let startX = 0;
let startWidth = 0;
let frame = 0;
let pendingWidth = 0;
let target: HTMLElement | null = null;
let pointerId = -1;

function onPointerDown(e: PointerEvent): void {
  if (e.button !== 0) return;
  e.preventDefault();
  e.stopPropagation();
  startX = e.clientX;
  startWidth = props.width;
  target = e.currentTarget as HTMLElement;
  pointerId = e.pointerId;
  target.setPointerCapture?.(e.pointerId);
  target.addEventListener("pointermove", onPointerMove);
  target.addEventListener("pointerup", onPointerUp);
  target.addEventListener("pointercancel", onPointerUp);
}

function onPointerMove(e: PointerEvent): void {
  pendingWidth = Math.max(props.min, startWidth + e.clientX - startX);
  if (frame) return;
  frame = requestAnimationFrame(() => {
    frame = 0;
    emit("resize", pendingWidth);
  });
}

function stop(): void {
  if (frame) cancelAnimationFrame(frame);
  frame = 0;
  if (!target) return;
  target.removeEventListener("pointermove", onPointerMove);
  target.removeEventListener("pointerup", onPointerUp);
  target.removeEventListener("pointercancel", onPointerUp);
  if (target.hasPointerCapture?.(pointerId))
    target.releasePointerCapture(pointerId);
  target = null;
}

function onPointerUp(): void {
  const width = pendingWidth;
  stop();
  if (width) emit("resize", width);
  pendingWidth = 0;
}

function onKeyDown(e: KeyboardEvent): void {
  const step = e.shiftKey ? 64 : 16;
  if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
    e.preventDefault();
    e.stopPropagation();
    const next = props.width + (e.key === "ArrowRight" ? step : -step);
    emit("resize", Math.max(props.min, next));
  } else if (e.key === "Enter") {
    e.preventDefault();
    e.stopPropagation();
    emit("autofit");
  }
}

onBeforeUnmount(stop);
</script>

<template>
  <span
    role="separator"
    aria-orientation="vertical"
    :aria-label="`Resize ${label}`"
    :aria-valuenow="Math.round(width)"
    :aria-valuemin="min"
    tabindex="-1"
    data-test="column-resize-handle"
    class="absolute inset-y-0 -right-1 z-[2] w-2 cursor-col-resize touch-none outline-none after:absolute after:inset-y-1.5 after:left-1/2 after:w-px after:-translate-x-1/2 after:bg-surface-300 after:opacity-0 after:transition-opacity hover:after:bg-primary-500 hover:after:opacity-100 focus-visible:after:w-0.5 focus-visible:after:bg-primary-500 focus-visible:after:opacity-100 dark:after:bg-surface-600"
    @pointerdown="onPointerDown"
    @dblclick.stop="emit('autofit')"
    @click.stop
    @keydown="onKeyDown"
  />
</template>
