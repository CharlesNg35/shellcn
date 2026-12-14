<script setup lang="ts">
import {
  ref,
  reactive,
  computed,
  onMounted,
  onBeforeUnmount,
  nextTick,
} from "vue";
import ToastEventBus from "primevue/toasteventbus";
import Button from "primevue/button";
import AppIcon from "./AppIcon.vue";
import { useToastPlacement } from "../composables/useToastClearance";
import { useNotificationsStore } from "../stores/notifications";
import type { ToastAction } from "../composables/toastAction";
import type { Icon } from "../types/projection";

// Sonner-style toaster: a collapsed stack that fans out on hover/focus. We
// subscribe to PrimeVue's ToastEventBus (what useToast().add emits on) so every
// existing call site keeps working while we own the rendering.

interface ToastMessage {
  severity?: string;
  summary?: string;
  detail?: string;
  life?: number;
  sticky?: boolean;
  action?: ToastAction;
}
interface Item {
  id: number;
  severity: string;
  summary?: string;
  detail?: string;
  life: number;
  sticky: boolean;
  action?: ToastAction;
  count: number;
  mounted: boolean;
  removing: boolean;
}
interface Tone {
  icon: Icon;
  accent: string;
  role: "status" | "alert";
}

const tones: Record<string, Tone> = {
  success: {
    icon: { type: "lucide", value: "circle-check" },
    accent: "text-emerald-500",
    role: "status",
  },
  error: {
    icon: { type: "lucide", value: "circle-alert" },
    accent: "text-rose-500",
    role: "alert",
  },
  warn: {
    icon: { type: "lucide", value: "triangle-alert" },
    accent: "text-amber-500",
    role: "alert",
  },
  info: {
    icon: { type: "lucide", value: "info" },
    accent: "text-sky-500",
    role: "status",
  },
};
function tone(severity: string): Tone {
  return tones[severity] ?? tones.info;
}

const MAX_VISIBLE = 3; // toasts kept fully opaque behind the front one when collapsed
const PEEK = 16; // px each stacked toast peeks above the one in front
const GAP = 14; // px between toasts when expanded
const SCALE_STEP = 0.055; // per-depth shrink when collapsed
const LEAVE_MS = 260; // must match the leave transition in style.css
const DEFAULT_HEIGHT = 64; // fallback until a toast is measured
const BOTTOM = 16; // px gap to the viewport edge, as right-4/bottom-4
const COLUMN = 356 + BOTTOM; // w-89 plus the right gutter

// The toaster lives for the whole app, so it starts the history recorder.
useNotificationsStore();

const items = ref<Item[]>([]); // newest first: index 0 is the front toast
const expanded = ref(false);
const heights = reactive<Record<number, number>>({});
const timers = new Map<
  number,
  { start: number; remaining: number; handle: number }
>();
let seq = 0;

const cards = new Map<number, HTMLElement>();
let ro: ResizeObserver | undefined;

function setCard(id: number, el: unknown): void {
  const node = el as HTMLElement | null;
  if (node) {
    cards.set(id, node);
    ro?.observe(node);
    heights[id] = node.offsetHeight;
  } else {
    const prev = cards.get(id);
    if (prev) {
      ro?.unobserve(prev);
      cards.delete(id);
    }
  }
}

function sameToast(item: Item, msg: ToastMessage): boolean {
  return (
    !item.removing &&
    item.severity === (msg.severity ?? "info") &&
    item.summary === msg.summary &&
    item.detail === msg.detail &&
    item.action?.label === msg.action?.label
  );
}

// A repeat of a toast still showing bumps its count and restarts its time,
// keeping the card (and any focus inside it) instead of stacking a copy.
function repeat(item: Item, msg: ToastMessage): void {
  item.count++;
  if (msg.action) item.action = msg.action;
  const rec = timers.get(item.id);
  if (!rec) return;
  window.clearTimeout(rec.handle);
  timers.delete(item.id);
  if (expanded.value) {
    timers.set(item.id, { start: Date.now(), remaining: item.life, handle: 0 });
  } else {
    startTimer(item.id, item.life);
  }
}

function add(msg: ToastMessage): void {
  const same = items.value.find((it) => sameToast(it, msg));
  if (same) {
    repeat(same, msg);
    return;
  }
  const id = ++seq;
  const item: Item = {
    id,
    severity: msg.severity ?? "info",
    summary: msg.summary,
    detail: msg.detail,
    life: msg.life ?? 3000,
    sticky: Boolean(msg.sticky),
    action: msg.action,
    count: 1,
    mounted: false,
    removing: false,
  };
  items.value.unshift(item);
  nextTick(() => {
    const it = items.value.find((x) => x.id === id);
    if (it) it.mounted = true;
  });
  if (!item.sticky && item.life > 0) startTimer(id, item.life);
}

function startTimer(id: number, life: number): void {
  const rec = { start: Date.now(), remaining: life, handle: 0 };
  rec.handle = window.setTimeout(() => dismiss(id), life);
  timers.set(id, rec);
}
function pauseTimers(): void {
  timers.forEach((rec) => {
    window.clearTimeout(rec.handle);
    rec.remaining -= Date.now() - rec.start;
  });
}
function resumeTimers(): void {
  timers.forEach((rec, id) => {
    rec.start = Date.now();
    rec.handle = window.setTimeout(
      () => dismiss(id),
      Math.max(0, rec.remaining),
    );
  });
}
function dismiss(id: number): void {
  const it = items.value.find((x) => x.id === id);
  if (!it || it.removing) return;
  it.removing = true;
  const rec = timers.get(id);
  if (rec) window.clearTimeout(rec.handle);
  timers.delete(id);
  window.setTimeout(() => {
    items.value = items.value.filter((x) => x.id !== id);
    delete heights[id];
  }, LEAVE_MS);
}

function runAction(item: Item): void {
  item.action?.run();
  dismiss(item.id);
}

function onExpand(): void {
  expanded.value = true;
  pauseTimers();
}
function onCollapse(): void {
  expanded.value = false;
  resumeTimers();
}

function heightOf(id: number): number {
  return heights[id] ?? DEFAULT_HEIGHT;
}
function offsetBefore(index: number): number {
  let acc = 0;
  for (let i = 0; i < index; i++) acc += heightOf(items.value[i].id);
  return acc;
}

const totalHeight = computed(() => {
  const list = items.value;
  if (!list.length) return 0;
  let h = 0;
  for (const it of list) h += heightOf(it.id);
  return h + (list.length - 1) * GAP;
});
const frontHeight = computed(() =>
  items.value[0] ? heightOf(items.value[0].id) : 0,
);
const { lift, flipped, top } = useToastPlacement(COLUMN, totalHeight, BOTTOM, {
  hold: expanded,
});
// Cards stack away from the anchored edge: upward at the bottom, downward when
// the toaster is flipped to the top.
const away = computed(() => (flipped.value ? 1 : -1));
const containerStyle = computed(() => ({
  height: `${expanded.value ? totalHeight.value : frontHeight.value}px`,
  ...(flipped.value
    ? { top: `${top.value}px` }
    : { bottom: `${BOTTOM + lift.value}px` }),
}));

function cardStyle(item: Item, index: number): Record<string, string | number> {
  const zIndex = items.value.length - index;
  const dir = away.value;
  const transformOrigin = flipped.value ? "top center" : "bottom center";
  if (!item.mounted) {
    return {
      transform: `translateY(${-dir * 28}px) scale(0.9)`,
      opacity: 0,
      zIndex,
      transformOrigin,
    };
  }
  if (item.removing) {
    const y = expanded.value
      ? dir * (offsetBefore(index) + index * GAP)
      : dir * index * PEEK;
    return {
      transform: `translateY(${y}px) scale(0.9)`,
      opacity: 0,
      zIndex,
      transformOrigin,
    };
  }
  if (expanded.value) {
    const y = dir * (offsetBefore(index) + index * GAP);
    return {
      transform: `translateY(${y}px) scale(1)`,
      opacity: 1,
      zIndex,
      transformOrigin,
    };
  }
  return {
    transform: `translateY(${dir * index * PEEK}px) scale(${Math.max(0, 1 - index * SCALE_STEP)})`,
    opacity: index < MAX_VISIBLE ? 1 : 0,
    zIndex,
    transformOrigin,
  };
}

function onAdd(msg: unknown): void {
  add(msg as ToastMessage);
}
function onClear(): void {
  items.value.forEach((it) => (it.removing = true));
  timers.forEach((rec) => window.clearTimeout(rec.handle));
  timers.clear();
  window.setTimeout(() => {
    items.value = [];
  }, LEAVE_MS);
}

onMounted(() => {
  ro = new ResizeObserver((entries) => {
    for (const entry of entries) {
      const el = entry.target as HTMLElement;
      const id = Number(el.dataset.toastId);
      if (id) heights[id] = el.offsetHeight;
    }
  });
  ToastEventBus.on("add", onAdd);
  ToastEventBus.on("remove-group", onClear);
  ToastEventBus.on("remove-all-groups", onClear);
});
onBeforeUnmount(() => {
  ToastEventBus.off("add", onAdd);
  ToastEventBus.off("remove-group", onClear);
  ToastEventBus.off("remove-all-groups", onClear);
  timers.forEach((rec) => window.clearTimeout(rec.handle));
  ro?.disconnect();
});
</script>

<template>
  <div
    class="shell-toaster fixed right-4 z-[1200] w-89 max-w-[calc(100vw-2rem)]"
    :data-placement="flipped ? 'top' : 'bottom'"
    :class="items.length ? 'pointer-events-auto' : 'pointer-events-none'"
    :style="containerStyle"
    @pointerenter="onExpand"
    @pointerleave="onCollapse"
    @focusin="onExpand"
    @focusout="onCollapse"
  >
    <div
      v-for="(item, index) in items"
      :key="item.id"
      :ref="(el) => setCard(item.id, el)"
      :data-toast-id="item.id"
      :role="tone(item.severity).role"
      :aria-live="tone(item.severity).role === 'alert' ? 'assertive' : 'polite'"
      class="shell-toast absolute inset-x-0 flex items-start gap-3 rounded-xl border border-surface-200 bg-surface-0 px-3.5 py-3 text-sm shadow-lg ring-1 ring-surface-950/5 dark:border-surface-700 dark:bg-surface-900 dark:ring-surface-0/5"
      :class="flipped ? 'top-0' : 'bottom-0'"
      :style="cardStyle(item, index)"
    >
      <AppIcon
        :icon="tone(item.severity).icon"
        :size="18"
        class="mt-0.5 shrink-0"
        :class="tone(item.severity).accent"
      />
      <div class="min-w-0 flex-1">
        <p
          v-if="item.summary"
          class="font-medium text-surface-900 dark:text-surface-0"
        >
          {{ item.summary }}
          <span
            v-if="item.count > 1"
            aria-hidden="true"
            data-test="toast-count"
            class="ml-1 text-xs font-normal text-muted-color tabular-nums"
            >×{{ item.count }}</span
          >
        </p>
        <p
          v-if="item.detail"
          class="mt-0.5 wrap-break-word whitespace-pre-line text-muted-color"
        >
          {{ item.detail }}
          <span
            v-if="item.count > 1 && !item.summary"
            aria-hidden="true"
            data-test="toast-count"
            class="ml-1 text-xs tabular-nums"
            >×{{ item.count }}</span
          >
        </p>
        <Button
          v-if="item.action"
          type="button"
          variant="link"
          size="small"
          class="mt-1 self-start"
          :label="item.action.label"
          @click="runAction(item)"
        />
      </div>
      <button
        type="button"
        aria-label="Dismiss"
        class="-mt-1 -mr-1 inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-full text-muted-color transition-colors outline-none hover:bg-surface-100 hover:text-surface-700 focus-visible:ring-2 focus-visible:ring-primary-500/40 dark:hover:bg-surface-800 dark:hover:text-surface-100"
        @click="dismiss(item.id)"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'x' }" :size="14" />
      </button>
    </div>
  </div>
</template>
