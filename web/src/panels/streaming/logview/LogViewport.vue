<script setup lang="ts">
import { computed, nextTick, onActivated, ref, watch } from "vue";
import { useVirtualizer } from "@tanstack/vue-virtual";
import Button from "primevue/button";
import AppIcon from "@/components/AppIcon.vue";
import LogRow from "./LogRow.vue";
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

const virtualizer = useVirtualizer(
  computed(() => ({
    count: props.lines.length,
    getScrollElement: () => scrollEl.value,
    estimateSize: () => ROW_HEIGHT,
    getItemKey: (index: number) => props.lines[index]?.id ?? index,
    overscan: 12,
  })),
);
const rows = computed(() => virtualizer.value.getVirtualItems());
const totalSize = computed(() => virtualizer.value.getTotalSize());

function measure(el: unknown): void {
  if (el instanceof Element) virtualizer.value.measureElement(el);
}

function scrollToBottom(): void {
  const el = scrollEl.value;
  if (el) el.scrollTop = el.scrollHeight;
}

function stickToBottom(): void {
  if (!following.value) return;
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
function markUserScroll(): void {
  userScrollUntil = performance.now() + 400;
}
function onKeydown(event: KeyboardEvent): void {
  if (
    ["ArrowUp", "ArrowDown", "PageUp", "PageDown", "Home", "End", " "].includes(
      event.key,
    )
  ) {
    markUserScroll();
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
  else if (!following.value && atBottom) following.value = true;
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
      @wheel.passive="markUserScroll"
      @touchmove.passive="markUserScroll"
      @pointerdown="markUserScroll"
      @pointermove="(e: PointerEvent) => e.buttons && markUserScroll()"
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
            :key="String(row.key)"
            :ref="measure"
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
