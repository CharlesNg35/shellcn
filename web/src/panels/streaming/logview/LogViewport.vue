<script setup lang="ts">
import { computed, nextTick, onActivated, ref, watch } from "vue";
import { useVirtualizer } from "@tanstack/vue-virtual";
import { useEventListener } from "@vueuse/core";
import Button from "primevue/button";
import AppIcon from "@/components/AppIcon.vue";
import LogRow from "./LogRow.vue";
import { useFixedRows } from "./useFixedRows";
import type { LogLine } from "./logLine";

const props = defineProps<{
  lines: LogLine[];
  wrap: boolean;
  timestamps: boolean;
  pattern: RegExp | null;
  newLines: number;
  // Past this many new lines the oldest have already rolled out of the buffer.
  newLinesLimit?: number;
}>();
const following = defineModel<boolean>("following", { required: true });
const emit = defineEmits<{ expand: [line: LogLine] }>();

const ROW_HEIGHT = 18;
const BOTTOM_SLOP = 24;
const scrollEl = ref<HTMLElement | null>(null);

// Unwrapped rows all have the same height and use arithmetic windowing;
// wrapped rows vary and are measured.
const fixed = useFixedRows(scrollEl, () => props.lines.length, ROW_HEIGHT);
const virtualizer = useVirtualizer(
  computed(() => ({
    count: props.wrap ? props.lines.length : 0,
    getScrollElement: () => scrollEl.value,
    estimateSize: () => ROW_HEIGHT,
    getItemKey: (index: number) => props.lines[index]?.id ?? index,
    overscan: 12,
  })),
);
const rows = computed(() =>
  props.wrap
    ? virtualizer.value
        .getVirtualItems()
        .map((r) => ({ index: r.index, start: r.start }))
    : fixed.rows.value,
);
const totalSize = computed(() =>
  props.wrap ? virtualizer.value.getTotalSize() : fixed.totalSize.value,
);

function measure(el: unknown): void {
  if (props.wrap && el instanceof Element) virtualizer.value.measureElement(el);
}

function scrollToBottom(): void {
  const el = scrollEl.value;
  if (el) el.scrollTop = el.scrollHeight;
  fixed.sync();
}

// While a pointer is held on the log (dragging the scrollbar, selecting text)
// new lines do not pull the view, so the scroll the user makes registers.
const pointerHeld = ref(false);
useEventListener(window, ["pointerup", "pointercancel"], () => {
  if (!pointerHeld.value) return;
  pointerHeld.value = false;
  stickToBottom();
});

function stickToBottom(): void {
  if (!following.value || pointerHeld.value) return;
  void nextTick(scrollToBottom);
}

watch(() => props.lines, stickToBottom);
watch(totalSize, stickToBottom);
watch(
  () => props.wrap,
  () => {
    virtualizer.value.measure();
    stickToBottom();
  },
);
onActivated(stickToBottom);

// Only a scroll the user started can pause or resume following: content
// growth and programmatic jumps also fire scroll events.
let userScrollUntil = 0;
let userScrolledUp = false;
function markUserScroll(up = false): void {
  userScrollUntil = performance.now() + 400;
  userScrolledUp = up;
}
// Scrolling up pauses at once: on a fast stream the next append would pull
// the view back to the bottom before the scroll event could tell.
function pauseOnUpward(): void {
  const el = scrollEl.value;
  if (following.value && el && el.scrollTop > 0) following.value = false;
}
function onWheel(event: WheelEvent): void {
  markUserScroll(event.deltaY < 0);
  if (event.deltaY < 0) pauseOnUpward();
}
let touchY: number | null = null;
function onTouchStart(event: TouchEvent): void {
  touchY = event.touches[0]?.clientY ?? null;
}
// A finger moving down scrolls the log up.
function onTouchMove(event: TouchEvent): void {
  const y = event.touches[0]?.clientY;
  const up = touchY !== null && y !== undefined && y > touchY;
  if (y !== undefined) touchY = y;
  markUserScroll(up);
  if (up) pauseOnUpward();
}
function onPointerDown(): void {
  pointerHeld.value = true;
  markUserScroll();
}
function onPointerMove(event: PointerEvent): void {
  if (event.buttons) markUserScroll();
}
function onKeydown(event: KeyboardEvent): void {
  if (
    ["ArrowUp", "ArrowDown", "PageUp", "PageDown", "Home", "End", " "].includes(
      event.key,
    )
  ) {
    const up = ["ArrowUp", "PageUp", "Home"].includes(event.key);
    markUserScroll(up);
    if (up) pauseOnUpward();
  }
}
let lastTop = 0;
function onScroll(): void {
  const el = scrollEl.value;
  if (!el) return;
  const atBottom =
    el.scrollHeight - el.scrollTop - el.clientHeight <= BOTTOM_SLOP;
  const movedUp = el.scrollTop < lastTop;
  lastTop = el.scrollTop;
  if (performance.now() > userScrollUntil) return;
  if (following.value && movedUp && !atBottom) following.value = false;
  else if (!following.value && atBottom && !userScrolledUp) {
    following.value = true;
  }
}

function jumpToLatest(): void {
  following.value = true;
  void nextTick(scrollToBottom);
}

watch(following, (on) => {
  if (on) stickToBottom();
});

const jumpLabel = computed(() => {
  const n = props.newLines;
  if (n <= 0) return "Jump to latest";
  const limit = props.newLinesLimit;
  const count =
    limit && n > limit ? `${limit.toLocaleString()}+` : n.toLocaleString();
  return `${count} new line${n === 1 ? "" : "s"} — jump to latest`;
});

defineExpose({ scrollToBottom, jumpToLatest });
</script>

<template>
  <div class="relative min-h-0 flex-1">
    <div
      ref="scrollEl"
      data-test="log-viewport"
      role="log"
      aria-label="Log output"
      tabindex="0"
      class="absolute inset-0 overflow-auto py-2 font-mono text-xs leading-[18px] text-surface-700 focus-visible:ring-2 focus-visible:ring-primary-500 focus-visible:outline-none focus-visible:ring-inset dark:text-surface-200"
      @scroll.passive="onScroll"
      @wheel.passive="onWheel"
      @touchstart.passive="onTouchStart"
      @touchmove.passive="onTouchMove"
      @pointerdown="onPointerDown"
      @pointermove="onPointerMove"
      @keydown="onKeydown"
    >
      <div
        class="relative"
        :class="wrap ? 'w-full' : 'min-w-full'"
        :style="{ height: `${totalSize}px` }"
      >
        <div
          class="absolute top-0 left-0"
          :class="wrap ? 'w-full' : 'min-w-full'"
          :style="{ transform: `translateY(${rows[0]?.start ?? 0}px)` }"
        >
          <div
            v-for="row in rows"
            :key="lines[row.index]?.id ?? row.index"
            :ref="measure"
            :class="wrap ? '' : 'h-[18px]'"
            :data-index="row.index"
            data-test="log-line"
          >
            <LogRow
              v-if="lines[row.index]"
              :line="lines[row.index]"
              :wrap="wrap"
              :timestamps="timestamps"
              :pattern="pattern"
              @expand="emit('expand', $event)"
            />
          </div>
        </div>
      </div>
      <slot />
    </div>
    <Transition
      enter-active-class="transition duration-150 motion-reduce:transition-none"
      enter-from-class="translate-y-2 opacity-0"
      leave-active-class="transition duration-100 motion-reduce:transition-none"
      leave-to-class="opacity-0"
    >
      <div
        v-if="!following"
        class="pointer-events-none absolute right-4 bottom-4 flex justify-end"
      >
        <Button
          class="pointer-events-auto shadow-lg"
          size="small"
          rounded
          data-test="log-jump-latest"
          :label="jumpLabel"
          @click="jumpToLatest"
        >
          <template #icon>
            <AppIcon
              :icon="{ type: 'lucide', value: 'arrow-down-to-line' }"
              :size="14"
            />
          </template>
        </Button>
      </div>
    </Transition>
  </div>
</template>
