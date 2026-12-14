<script setup lang="ts">
import {
  computed,
  nextTick,
  onActivated,
  onMounted,
  onUnmounted,
  ref,
  watch,
} from "vue";
import { useDebounceFn } from "@vueuse/core";
import { useStream } from "@/composables/useStream";
import { useTheme } from "@/composables/useTheme";
import { usePanelActive, useRenderGate } from "@/composables/panelLifecycle";
import PanelLoader from "@/components/PanelLoader.vue";
import {
  CanvasScaleMode,
  CanvasWheelMode,
  type CanvasPanelConfig,
  type CanvasScaleMode as ProjectionCanvasScaleMode,
} from "@/types/projection";
import type { PanelProps } from "../core/types";
import { parseCanvasFrame } from "./canvas/parser";
import {
  Canvas2DRenderer,
  type CanvasRendererSize,
  type CanvasResizeOptions,
} from "./canvas/renderer2d";
import type {
  CanvasFrame,
  CanvasModifierState,
  CanvasOutgoingEvent,
} from "./canvas/types";
import StreamStatusBar from "./StreamStatusBar.vue";

const props = defineProps<PanelProps>();

const cfg = computed(() => props.config as CanvasPanelConfig | undefined);
const panelEl = ref<HTMLElement | null>(null);
const canvasEl = ref<HTMLCanvasElement | null>(null);
const hasRenderedFrame = ref(false);
const frameError = ref("");
const { theme } = useTheme();

const renderer = new Canvas2DRenderer((event) => sendEvent(event));

let resizeObserver: ResizeObserver | undefined;
let capturedRegionId: string | undefined;
let pointerMoveFrame = 0;
let pendingPointerMove: CanvasOutgoingEvent | undefined;
const canvasScrollKeys = new Set([
  "ArrowDown",
  "ArrowLeft",
  "ArrowRight",
  "ArrowUp",
  "End",
  "Home",
  "PageDown",
  "PageUp",
  " ",
  "Spacebar",
]);

const isInteractive = computed(
  () => cfg.value?.interactive || cfg.value?.keyboard || cfg.value?.pointer,
);
const pointerEnabled = computed(
  () => cfg.value?.pointer ?? isInteractive.value,
);
const keyboardEnabled = computed(
  () => cfg.value?.keyboard ?? isInteractive.value,
);
const resizeEvents = computed(() => cfg.value?.resizeEvents ?? true);
const scaleMode = computed<ProjectionCanvasScaleMode>(() => {
  if (cfg.value?.scaleMode) return cfg.value.scaleMode;
  return CanvasScaleMode.Resize;
});
const scrollable = computed(() => scaleMode.value === CanvasScaleMode.Scroll);
const wheelEnabled = computed(() => isInteractive.value && !scrollable.value);
const wheelMode = computed(() => cfg.value?.wheelMode || CanvasWheelMode.Auto);
const canvasRole = computed(() =>
  isInteractive.value ? "application" : "img",
);
const viewportClass = computed(() => {
  switch (scaleMode.value) {
    case CanvasScaleMode.Fit:
      return "grid place-items-center overflow-hidden";
    case CanvasScaleMode.Scroll:
      return "overflow-auto overscroll-contain";
    default:
      return "overflow-hidden";
  }
});
const canvasAriaLabel = computed(
  () =>
    cfg.value?.ariaLabel ||
    (isInteractive.value ? "Interactive canvas panel" : "Canvas visualization"),
);
const { status, error, send, reconnect } = useStream(
  props.connectionId,
  props.source,
  { resource: props.resource, record: props.record },
  onFrame,
);

const showInitialLoader = computed(
  () =>
    !hasRenderedFrame.value &&
    !frameError.value &&
    status.value === "connecting",
);
const showEmptyState = computed(
  () =>
    !hasRenderedFrame.value &&
    !frameError.value &&
    status.value !== "connecting",
);

function setupCanvas(): void {
  const canvas = canvasEl.value;
  if (!canvas) return;
  renderer.attach(canvas);
  resizeCanvas();
}

function resizeCanvas(): void {
  const parent = panelEl.value;
  if (!parent) return;
  const size = renderer.resize(
    parent,
    cfg.value?.background,
    cfg.value?.hidpi !== false,
    canvasResizeOptions(),
  );
  if (resizeEvents.value) void sendResize(size);
}

// Layout changes arrive in bursts while a split or window is dragged; the
// canvas follows every one locally, the plugin only needs the settled size.
const sendResize = useDebounceFn(
  (size: CanvasRendererSize) =>
    sendEvent({ type: "resize", ...size, theme: theme.value }),
  100,
  { maxWait: 500 },
);

function canvasResizeOptions(): CanvasResizeOptions {
  return {
    mode: scaleMode.value,
    width: cfg.value?.width,
    height: cfg.value?.height,
    minScale: cfg.value?.minScale,
    maxScale: cfg.value?.maxScale,
  };
}

// Frames are a command stream, drawn in order and at most a pass per
// animation frame; none is drawn while the panel is hidden. Commands that
// answer the plugin (or speak) never wait: a hidden panel draws its backlog
// and the frame carrying them at once, so a plugin never stalls on a
// background tab. A long hidden backlog keeps only the drawing since its
// newest full clear; with no clear it is dropped, and showing the panel asks
// the plugin to repaint (a resize event).
const REPLY_COMMANDS = new Set(["measureText", "snapshot", "announce"]);
const MAX_PENDING_FRAMES = 500;
const FRAMES_PER_PASS = 50;
const active = usePanelActive();
let pendingFrames: CanvasFrame[] = [];
let repaintWhenShown = false;
const gate = useRenderGate(drawPending, active);

function answersPlugin(frame: CanvasFrame): boolean {
  return frame.commands.some((c) => REPLY_COMMANDS.has(c.type));
}

function onFrame(raw: string): void {
  let frame: CanvasFrame;
  try {
    frame = parseCanvasFrame(raw);
  } catch (err) {
    frameError.value = `Invalid canvas frame: ${(err as Error).message}`;
    return;
  }
  pendingFrames.push(frame);
  if (!active.value && answersPlugin(frame)) {
    drawFrames(pendingFrames.splice(0));
    return;
  }
  if (pendingFrames.length > MAX_PENDING_FRAMES) trimBacklog();
  gate.schedule();
}

function startsWithFullClear(frame: CanvasFrame): boolean {
  const first = frame.commands[0];
  return first?.type === "clear" && !("width" in first) && !("height" in first);
}

// Drawing before the newest full clear is painted over, so only its replies
// are kept, in order.
function trimBacklog(): void {
  let from = pendingFrames.length - 1;
  while (from >= 0 && !startsWithFullClear(pendingFrames[from])) from--;
  const replies = pendingFrames
    .slice(0, from < 0 ? pendingFrames.length : from)
    .map((frame) => ({
      commands: frame.commands.filter((c) => REPLY_COMMANDS.has(c.type)),
    }))
    .filter((frame) => frame.commands.length);
  if (from < 0) {
    pendingFrames = replies;
    repaintWhenShown = true;
  } else {
    pendingFrames = [...replies, ...pendingFrames.slice(from)];
  }
}

// A frame's error stays shown until a full repaint (a frame opening with a
// full clear) draws cleanly, so a broken frame is never silently wiped.
function drawFrames(frames: CanvasFrame[]): void {
  for (const frame of frames) {
    try {
      renderer.render(frame, cfg.value?.background);
      hasRenderedFrame.value = true;
      if (startsWithFullClear(frame)) frameError.value = "";
    } catch (err) {
      frameError.value = `Invalid canvas frame: ${(err as Error).message}`;
    }
  }
}

function drawPending(): void {
  drawFrames(pendingFrames.splice(0, FRAMES_PER_PASS));
  if (pendingFrames.length) {
    gate.schedule();
    return;
  }
  if (repaintWhenShown) {
    repaintWhenShown = false;
    renderer.render({ commands: [{ type: "clear" }] }, cfg.value?.background);
    sendEvent({ type: "resize", ...renderer.size(), theme: theme.value });
  }
}

function onPointer(ev: MouseEvent | PointerEvent): void {
  if (!pointerEnabled.value) return;
  ev.preventDefault();
  if (cfg.value?.focusOnPointer ?? true) canvasEl.value?.focus();
  const point = renderer.pointFromEvent(ev);
  const region = capturedRegionId
    ? renderer
        .currentRegions()
        .find((candidate) => candidate.id === capturedRegionId)
    : renderer.regionAt(point);
  if (canvasEl.value) canvasEl.value.style.cursor = region?.cursor || "default";
  if (
    "pointerId" in ev &&
    region?.capturePointer &&
    ev.type === "pointerdown"
  ) {
    canvasEl.value?.setPointerCapture?.(ev.pointerId);
    capturedRegionId = region.id;
  }
  if (
    "pointerId" in ev &&
    (ev.type === "pointerup" || ev.type === "pointercancel")
  ) {
    canvasEl.value?.releasePointerCapture?.(ev.pointerId);
    capturedRegionId = undefined;
  }
  const event: CanvasOutgoingEvent = {
    type: "pointer",
    event: ev.type,
    x: point.x,
    y: point.y,
    button: ev.button,
    buttons: ev.buttons,
    pointerId: "pointerId" in ev ? ev.pointerId : undefined,
    pointerType: "pointerType" in ev ? ev.pointerType : undefined,
    regionId: region?.id,
    modifiers: modifiers(ev),
  };
  if (ev.type === "pointermove") {
    pendingPointerMove = event;
    if (!pointerMoveFrame)
      pointerMoveFrame = requestAnimationFrame(flushPointerMove);
    return;
  }
  flushPointerMove();
  sendEvent(event);
}

function flushPointerMove(): void {
  if (pointerMoveFrame) {
    cancelAnimationFrame(pointerMoveFrame);
    pointerMoveFrame = 0;
  }
  const event = pendingPointerMove;
  pendingPointerMove = undefined;
  if (event) sendEvent(event);
}

function onWheel(ev: WheelEvent): void {
  if (!shouldSendWheel(ev)) return;
  ev.preventDefault();
  const point = renderer.pointFromEvent(ev);
  sendEvent({
    type: "wheel",
    x: point.x,
    y: point.y,
    deltaX: ev.deltaX,
    deltaY: ev.deltaY,
    deltaMode: ev.deltaMode,
    modifiers: modifiers(ev),
  });
}

function shouldSendWheel(ev: WheelEvent): boolean {
  switch (wheelMode.value) {
    case CanvasWheelMode.None:
      return false;
    case CanvasWheelMode.Capture:
      return true;
    case CanvasWheelMode.Modified:
      return ev.altKey || ev.ctrlKey || ev.metaKey;
    default:
      return Boolean(wheelEnabled.value);
  }
}

function onKey(ev: KeyboardEvent): void {
  if (!keyboardEnabled.value) return;
  if (shouldPreventCanvasKeyDefault(ev)) ev.preventDefault();
  sendEvent({
    type: "key",
    event: ev.type,
    key: ev.key,
    code: ev.code,
    repeat: ev.repeat,
    modifiers: modifiers(ev),
  });
}

function shouldPreventCanvasKeyDefault(ev: KeyboardEvent): boolean {
  if (ev.type !== "keydown") return false;
  if (ev.altKey || ev.ctrlKey || ev.metaKey) return false;
  return canvasScrollKeys.has(ev.key) || canvasScrollKeys.has(ev.code);
}

function sendEvent(event: CanvasOutgoingEvent): void {
  send(JSON.stringify(event));
}

function modifiers(
  ev: MouseEvent | KeyboardEvent | WheelEvent,
): CanvasModifierState {
  return {
    alt: ev.altKey,
    ctrl: ev.ctrlKey,
    meta: ev.metaKey,
    shift: ev.shiftKey,
  };
}

onMounted(() => {
  setupCanvas();
  if (panelEl.value) {
    resizeObserver = new ResizeObserver(() => resizeCanvas());
    resizeObserver.observe(panelEl.value);
  }
});

onActivated(() => resizeCanvas());

onUnmounted(() => {
  resizeObserver?.disconnect();
  if (pointerMoveFrame) cancelAnimationFrame(pointerMoveFrame);
  pointerMoveFrame = 0;
  pendingPointerMove = undefined;
  renderer.dispose();
});

watch(status, (next) => {
  if (next === "open")
    void nextTick(() =>
      sendEvent({ type: "ready", ...renderer.size(), theme: theme.value }),
    );
});

watch(theme, () => {
  if (status.value === "open") resizeCanvas();
});
</script>

<template>
  <div class="flex h-full min-h-0 flex-col bg-surface-0 dark:bg-surface-950">
    <StreamStatusBar
      :status="status"
      :error="error"
      can-reconnect
      @reconnect="reconnect"
    />
    <div
      ref="panelEl"
      data-test="canvas-panel-viewport"
      class="relative min-h-0 flex-1"
      :class="viewportClass"
      :style="{ background: cfg?.background || 'transparent' }"
    >
      <canvas
        ref="canvasEl"
        data-test="canvas-panel-canvas"
        class="block size-full outline-none focus-visible:ring-2 focus-visible:ring-primary-500"
        :tabindex="keyboardEnabled ? 0 : -1"
        :aria-label="canvasAriaLabel"
        :role="canvasRole"
        @pointerdown="onPointer"
        @pointerup="onPointer"
        @pointermove="onPointer"
        @pointercancel="onPointer"
        @wheel="onWheel"
        @keydown="onKey"
        @keyup="onKey"
      />
      <p class="sr-only">
        {{
          cfg?.instructions ||
          "This panel is controlled by the active plugin. Use keyboard and pointer input when available."
        }}
      </p>
      <PanelLoader v-if="showInitialLoader" class="absolute inset-0" />
      <div
        v-else-if="showEmptyState"
        class="pointer-events-none absolute inset-0 grid place-items-center p-4 text-sm text-muted-color"
      >
        No canvas frames yet.
      </div>
      <div
        v-else-if="frameError"
        role="alert"
        aria-live="assertive"
        class="pointer-events-none absolute inset-0 grid place-items-center p-4 text-sm text-muted-color"
      >
        {{ frameError }}
      </div>
    </div>
  </div>
</template>
