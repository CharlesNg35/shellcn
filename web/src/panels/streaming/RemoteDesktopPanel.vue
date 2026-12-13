<script setup lang="ts">
import {
  computed,
  nextTick,
  onMounted,
  onUnmounted,
  ref,
  useId,
  watch,
} from "vue";
import Button from "primevue/button";
import { useEventListener, useTimeoutFn } from "@vueuse/core";
import { ApiError } from "@/api/client";
import { prepareStream, resolveParams } from "@/api/dataSource";
import { registerConnectionCleanup } from "@/stores/connectionCleanup";
import { useLiveBudgetStore } from "@/stores/liveBudget";
import { useConnectionsStore } from "@/stores/connections";
import { EVICTED_REASON } from "@/stores/streamChannels";
import { usePanelActive, usePanelLive } from "@/composables/panelLifecycle";
import {
  useDesktopRecorder,
  desktopRecordingSupported,
} from "@/composables/useDesktopRecorder";
import AppIcon from "@/components/AppIcon.vue";
import PanelLoader from "@/components/PanelLoader.vue";
import {
  RecordingPolicy,
  type RemoteDesktopPanelConfig,
} from "@/types/projection";
import type { PanelProps } from "../core/types";
import {
  connectRemoteDesktop,
  preloadRemoteDesktop,
  type RemoteDesktopSession,
  type RemoteDesktopStatus,
} from "./remoteDesktop/connect";
import ConnectionNotice from "@/components/shared/ConnectionNotice.vue";
import DesktopToolbar from "./remoteDesktop/DesktopToolbar.vue";
import {
  channelStatus,
  desktopNotice,
  statusLabel,
  type DesktopStatus,
} from "./remoteDesktop/desktopState";
import { useToolbarReveal } from "@/composables/useToolbarReveal";
import { useAutoReconnect } from "./terminal/useAutoReconnect";
import { useDesktopControls } from "./remoteDesktop/useDesktopControls";
import { ESCAPE_CHORD_LABEL } from "./remoteDesktop/useEscapeChord";
import { useRecordingFeedback } from "./remoteDesktop/useRecordingFeedback";

const props = defineProps<PanelProps>();

const loaded = ref(false);
const status = ref<DesktopStatus>("connecting");
const error = ref<string | null>(null);
const reconnecting = ref(false);
const closeCode = ref<number | undefined>(undefined);
const failureStatus = ref<number | undefined>(undefined);
const container = ref<HTMLElement | null>(null);
const root = ref<HTMLElement | null>(null);
const toolbar = ref<InstanceType<typeof DesktopToolbar> | null>(null);
const instructionsId = useId();
const resumeRecording = ref(false);
let remoteSession: RemoteDesktopSession | null = null;
let activeRun = 0;
let runAbort: AbortController | null = null;
let unregisterConnectionCleanup: (() => void) | undefined;
let disposed = false;

const budget = useLiveBudgetStore();
const panel = usePanelLive();
const active = usePanelActive();
const budgetKey = `desktop:${props.connectionId}:${useId()}`;

const remoteConfig = computed(
  () => props.config as Partial<RemoteDesktopPanelConfig> | undefined,
);
const connections = useConnectionsStore();
const enforcedViewOnly = computed(() => {
  const field = remoteConfig.value?.viewOnlyField;
  if (!field) return false;
  return connections.byId(props.connectionId)?.config?.[field] === true;
});
const controls = useDesktopControls({
  connectionId: () => props.connectionId,
  root,
  viewport: container,
  config: remoteConfig,
  session: () => remoteSession,
  ready: loaded,
  enforcedViewOnly: () => enforcedViewOnly.value,
  onEscape: () => toolbar.value?.focusFirst(),
});

// Close codes from 4000 up carry an HTTP status the server decided on.
const FINAL_CLOSE_CODES = 4000;
const channel = computed(() => channelStatus(status.value, closeCode.value));
const auto = useAutoReconnect({
  status: computed(() => channel.value.status),
  closeCode: computed(() => channel.value.closeCode),
  failureStatus,
  busy: reconnecting,
  reconnect: connectRemote,
});
// When the desktop on screen first showed, and how long it lasted once it ended.
let shownAt: number | null = null;
const lastedMs = ref<number>();
function endShown(): void {
  if (shownAt === null) return;
  lastedMs.value = Date.now() - shownAt;
  shownAt = null;
}
const stateInput = computed(() => ({
  status: status.value,
  phase: auto.phase.value,
  attempt: auto.attempt.value,
  secondsLeft: auto.secondsLeft.value,
  online: auto.online.value,
  error: error.value,
  lastedMs: lastedMs.value,
}));
const notice = computed(() => desktopNotice(stateInput.value));
const toolbarStatus = computed(() => statusLabel(stateInput.value));
const noticeAction = computed(() => {
  const n = notice.value;
  if (!n || n.action === "none") return undefined;
  return n.action === "waiting"
    ? "Reconnect now"
    : (n.actionLabel ?? "Reconnect");
});
const firstConnect = computed(
  () => status.value === "connecting" && auto.phase.value === "idle",
);

const dock = ref<HTMLElement | null>(null);
const reveal = useToolbarReveal(
  controls.fullscreen.isFullscreen,
  "shellcn.desktop.toolbar-pinned",
);
useEventListener(
  root,
  "pointermove",
  (event: PointerEvent) =>
    reveal.onPointerMove(
      event,
      root.value?.getBoundingClientRect().top ?? 0,
      dock.value?.getBoundingClientRect().bottom ?? 0,
    ),
  { capture: true, passive: true },
);

// The first time the desktop takes the keyboard, say so and how to get it back.
const captureHint = ref(false);
let hintShown = false;
const hideHint = useTimeoutFn(() => (captureHint.value = false), 4000, {
  immediate: false,
});

// The viewport is the tab stop, but noVNC only reads keys on its own canvas.
function onViewportFocus(event: FocusEvent): void {
  if (event.target === container.value) remoteSession?.focus();
  if (loaded.value && !hintShown) {
    hintShown = true;
    captureHint.value = true;
    hideHint.start();
  }
  void controls.clipboard.syncOnFocus();
}

const descriptor = computed(() => props.recording ?? null);
const recordable = computed(
  () =>
    descriptor.value && descriptor.value.policy !== RecordingPolicy.Disabled,
);
const forced = computed(
  () => descriptor.value?.policy === RecordingPolicy.Auto,
);
const unsupported = computed(
  () => Boolean(recordable.value) && !desktopRecordingSupported(),
);

const streamRef = computed(() => ({
  routeId: props.source?.routeId ?? "",
  params: resolveParams(props.source?.params, {
    resource: props.resource,
    record: props.record,
  }),
}));

const recorder = useDesktopRecorder(props.connectionId, streamRef);
useRecordingFeedback(recorder.recording, recorder.failed, recorder.truncatedAt);

function findCanvas():
  (HTMLCanvasElement & { captureStream(): MediaStream }) | null {
  return (
    (container.value?.querySelector("canvas") as
      (HTMLCanvasElement & { captureStream(): MediaStream }) | null) ?? null
  );
}

function wait(ms: number): Promise<void> {
  return new Promise((resolve) => window.setTimeout(resolve, ms));
}

async function waitForCanvas(
  timeoutMs = 2000,
): Promise<(HTMLCanvasElement & { captureStream(): MediaStream }) | null> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    await nextTick();
    const canvas = findCanvas();
    if (canvas && canvas.width > 0 && canvas.height > 0) return canvas;
    await wait(50);
  }
  return findCanvas();
}

async function beginCapture(): Promise<boolean> {
  const canvas = await waitForCanvas();
  if (!canvas) return false;
  return recorder.start(canvas);
}

async function startDesiredRecording(): Promise<boolean> {
  resumeRecording.value = true;
  const started = await beginCapture();
  if (!started) resumeRecording.value = false;
  return started;
}

async function stopDesiredRecording(): Promise<void> {
  resumeRecording.value = false;
  await recorder.stop();
}

function disconnectRemote(): void {
  activeRun += 1;
  runAbort?.abort();
  runAbort = null;
  budget.unregister(budgetKey);
  void recorder.stop();
  const current = remoteSession;
  remoteSession = null;
  current?.disconnect();
}

function evictRemote(): void {
  endShown();
  auto.cancel();
  disconnectRemote();
  loaded.value = false;
  status.value = "evicted";
  error.value = EVICTED_REASON;
}

// A recording counts as pinned: a background budget must never cut it short.
function syncPresence(): void {
  budget.setVisible(budgetKey, budgetKey, active.value);
  budget.setPinned(
    budgetKey,
    budgetKey,
    panel.pinned.value || recorder.recording.value,
  );
}

// Hidden desktops stop requesting frames unless a recording needs them.
function syncFramePause(): void {
  remoteSession?.setPaused(!active.value && !recorder.recording.value);
}

watch([active, panel.pinned], () => {
  syncPresence();
  syncFramePause();
});
watch(
  () => recorder.recording.value,
  () => {
    syncPresence();
    syncFramePause();
  },
);

async function handleEngineStatus(
  run: number,
  nextStatus: RemoteDesktopStatus,
): Promise<void> {
  if (run !== activeRun) return;
  if (nextStatus === "ready") {
    shownAt ??= Date.now();
    lastedMs.value = undefined;
    controls.apply();
    status.value = "ready";
    loaded.value = true;
    error.value = null;
    if (forced.value || resumeRecording.value) {
      const recordingStarted = await beginCapture();
      if (!recordingStarted && forced.value && run === activeRun) {
        status.value = "recording-failed";
        loaded.value = false;
        const current = remoteSession;
        remoteSession = null;
        activeRun += 1;
        current?.disconnect();
      }
    }
    return;
  }

  if (nextStatus !== "connecting") budget.unregister(budgetKey);
  endShown();
  if (recorder.recording.value) resumeRecording.value = true;
  void recorder.stop();
  loaded.value = false;
  if (
    nextStatus === "disconnected" &&
    status.value !== "ready" &&
    status.value !== "connecting"
  ) {
    return;
  }
  // A close before the first picture is a failed attempt (a target still
  // booting accepts and drops), not the remote ending a session: retry it.
  if (
    status.value === "connecting" &&
    (nextStatus === "disconnected" || nextStatus === "connection-lost") &&
    (closeCode.value === undefined || closeCode.value < FINAL_CLOSE_CODES)
  ) {
    error.value ??=
      "The remote desktop closed the connection before showing the screen.";
    status.value = "error";
    return;
  }
  status.value = nextStatus;
}

async function connectRemote(): Promise<void> {
  // A forced recording on a browser that cannot capture is denied before connect.
  error.value = null;
  closeCode.value = undefined;
  failureStatus.value = undefined;
  if (forced.value && unsupported.value) {
    status.value = "recording-unsupported";
    return;
  }
  disconnectRemote();
  const run = ++activeRun;
  const abort = new AbortController();
  runAbort = abort;
  status.value = "connecting";
  loaded.value = false;
  try {
    if (!props.source || !container.value) {
      status.value = "missing-route";
      return;
    }
    preloadRemoteDesktop();
    const stream = await prepareStream(props.connectionId, props.source, {
      resource: props.resource,
      record: props.record,
    });
    if (run !== activeRun || disposed) return;
    const session = await connectRemoteDesktop({
      target: container.value,
      url: stream.url,
      config: remoteConfig.value ?? {},
      signal: abort.signal,
      hooks: {
        status: (nextStatus) => {
          void handleEngineStatus(run, nextStatus);
        },
        error: (message) => {
          if (run !== activeRun) return;
          error.value = message;
        },
        clipboard: (text) => {
          if (run === activeRun) void controls.clipboard.onRemoteCopy(text);
        },
        closed: (code) => {
          if (run === activeRun) closeCode.value = code;
        },
      },
    });
    if (run !== activeRun || disposed) {
      session.disconnect();
      return;
    }
    remoteSession = session;
    budget.register(budgetKey, {
      title: panel.title.value ?? "Remote desktop",
      evict: evictRemote,
    });
    syncPresence();
    syncFramePause();
  } catch (e) {
    if (run !== activeRun) return;
    failureStatus.value = e instanceof ApiError ? e.status : undefined;
    error.value = (e as Error).message || "Remote desktop unavailable";
    loaded.value = false;
    status.value = "error";
  }
}

async function onReconnect(): Promise<void> {
  auto.cancel();
  reconnecting.value = true;
  try {
    await connectRemote();
  } finally {
    reconnecting.value = false;
  }
}

onMounted(() => {
  unregisterConnectionCleanup = registerConnectionCleanup((connectionId) => {
    if (connectionId === props.connectionId) disconnectRemote();
  });
  void connectRemote();
});

onUnmounted(() => {
  disposed = true;
  unregisterConnectionCleanup?.();
  unregisterConnectionCleanup = undefined;
  disconnectRemote();
  budget.forget(budgetKey);
  recorder.dispose();
  loaded.value = false;
});
</script>

<template>
  <div ref="root" class="relative flex h-full flex-col bg-surface-950">
    <div
      ref="dock"
      :class="
        reveal.floating.value
          ? 'absolute inset-x-0 top-0 z-30 transition-transform duration-200 motion-reduce:transition-none'
          : ''
      "
      :style="
        reveal.floating.value && !reveal.shown.value
          ? { transform: 'translateY(-100%)' }
          : undefined
      "
      data-testid="desktop-toolbar-dock"
      @focusin="reveal.onFocusIn"
      @focusout="reveal.onFocusOut"
    >
      <DesktopToolbar
        ref="toolbar"
        v-model:scale-mode="controls.scaleMode.value"
        v-model:quality="controls.quality.value"
        v-model:view-only="controls.viewOnly.value"
        v-model:clipboard-text="controls.clipboardText.value"
        v-model:auto-sync-clipboard="controls.autoSyncClipboard.value"
        v-model:pinned="reveal.pinned.value"
        :status="toolbarStatus"
        :view-only-locked="controls.viewOnlyLocked.value"
        :ready="loaded"
        :can-resize="controls.canResize.value"
        :syncs-clipboard="controls.syncsClipboard.value"
        :rate="controls.rate.value"
        :remote-text="controls.clipboard.remoteText.value"
        :remote-too-large="controls.clipboard.remoteTooLarge.value"
        :clipboard-error="controls.clipboard.lastError.value"
        :fullscreen="controls.fullscreen.isFullscreen.value"
        @combo="controls.sendCombo"
        @toggle-fullscreen="controls.fullscreen.toggle"
        @send-clipboard="controls.clipboard.send"
        @type-text="controls.clipboard.type"
        @read-local="controls.pasteLocal"
        @engaged="reveal.engaged.value = $event"
      >
        <div
          v-if="recordable"
          class="flex items-center justify-end gap-2 text-xs"
        >
          <span
            v-if="recorder.recording.value"
            class="inline-flex items-center gap-1.5 rounded-full bg-rose-500/10 px-2 py-0.5 font-medium text-rose-300"
            role="status"
            aria-label="Recording this desktop session"
          >
            <span
              class="h-2 w-2 rounded-full bg-rose-400 motion-safe:animate-pulse"
              aria-hidden="true"
            />
            REC
          </span>
          <Button
            v-if="!forced && !recorder.recording.value"
            type="button"
            :disabled="unsupported || !loaded"
            size="small"
            severity="secondary"
            outlined
            @click="startDesiredRecording"
          >
            <span class="h-2 w-2 rounded-full bg-rose-400" aria-hidden="true" />
            Record
          </Button>
          <Button
            v-if="!forced && recorder.recording.value"
            type="button"
            size="small"
            severity="secondary"
            outlined
            @click="stopDesiredRecording"
          >
            <AppIcon :icon="{ type: 'lucide', value: 'square' }" :size="12" />
            Stop
          </Button>
          <span v-if="unsupported" class="text-amber-400">
            Recording unavailable in this browser
          </span>
        </div>
      </DesktopToolbar>
    </div>

    <div
      ref="container"
      class="relative min-h-0 flex-1 outline-offset-[-2px] focus-within:outline-2 focus-within:outline-primary-500/70 focus-within:outline-solid [&_canvas]:shadow-[0_0_0_1px_var(--p-surface-700),0_8px_32px_rgb(0_0_0/0.45)]"
      role="application"
      tabindex="0"
      aria-label="Remote desktop viewport"
      :aria-describedby="instructionsId"
      @focusin="onViewportFocus"
    >
      <p :id="instructionsId" class="sr-only">
        Keys typed here go to the remote machine. Press {{ ESCAPE_CHORD_LABEL }}
        together to return focus to the page.
      </p>
      <Transition
        enter-from-class="opacity-0"
        leave-to-class="opacity-0"
        enter-active-class="transition-opacity duration-200 motion-reduce:transition-none"
        leave-active-class="transition-opacity duration-75 motion-reduce:transition-none"
      >
        <div
          v-if="captureHint && loaded && !reveal.engaged.value"
          class="pointer-events-none absolute top-3 left-1/2 z-10 -translate-x-1/2 rounded-full bg-surface-900/90 px-3 py-1 text-xs text-surface-100 shadow-lg"
          aria-hidden="true"
          data-testid="desktop-capture-hint"
        >
          Keyboard goes to the remote desktop · press
          <kbd class="font-mono">{{ ESCAPE_CHORD_LABEL }}</kbd> to release it
        </div>
      </Transition>
      <PanelLoader
        v-if="!loaded && firstConnect"
        label="Connecting"
        class="absolute inset-0"
      />
      <div
        v-if="notice && !loaded"
        class="pointer-events-none absolute inset-0 z-20 flex items-center justify-center bg-black/60"
      >
        <ConnectionNotice
          data-test="desktop-notice"
          class="w-[min(26rem,calc(100%-2rem))]"
          :title="notice.title"
          :detail="notice.detail"
          :tone="notice.tone === 'ok' ? 'info' : notice.tone"
          :busy="notice.busy"
          :action-label="noticeAction"
          :retrying="notice.action === 'waiting'"
          :disabled="reconnecting"
          @reconnect="onReconnect"
          @cancel="auto.cancel"
        />
      </div>
    </div>
  </div>
</template>
