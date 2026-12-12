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
  type RemoteDesktopSession,
  type RemoteDesktopStatus,
} from "./remoteDesktop/connect";
import StreamStatusBar from "./StreamStatusBar.vue";
import DesktopToolbar from "./remoteDesktop/DesktopToolbar.vue";
import { useDesktopControls } from "./remoteDesktop/useDesktopControls";
import { ESCAPE_CHORD_LABEL } from "./remoteDesktop/useEscapeChord";
import { useRecordingFeedback } from "./remoteDesktop/useRecordingFeedback";

const props = defineProps<PanelProps>();

const loaded = ref(false);
const status = ref("connecting");
const error = ref<string | null>(null);
const reconnecting = ref(false);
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

// The viewport is the tab stop, but noVNC only reads keys on its own canvas.
function onViewportFocus(event: FocusEvent): void {
  if (event.target === container.value) remoteSession?.focus();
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
  | (HTMLCanvasElement & { captureStream(): MediaStream })
  | null {
  return (
    (container.value?.querySelector("canvas") as
      | (HTMLCanvasElement & { captureStream(): MediaStream })
      | null) ?? null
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
  status.value = nextStatus;
}

async function connectRemote(): Promise<void> {
  // A forced recording on a browser that cannot capture is denied before connect.
  error.value = null;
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
    status.value = "error";
    error.value = (e as Error).message || "Remote desktop unavailable";
    loaded.value = false;
  }
}

async function onReconnect(): Promise<void> {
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
  <div ref="root" class="flex h-full flex-col bg-black">
    <DesktopToolbar
      ref="toolbar"
      v-model:scale-mode="controls.scaleMode.value"
      v-model:quality="controls.quality.value"
      v-model:view-only="controls.viewOnly.value"
      v-model:clipboard-text="controls.clipboardText.value"
      v-model:auto-sync-clipboard="controls.autoSyncClipboard.value"
      :view-only-locked="controls.viewOnlyLocked.value"
      :ready="loaded"
      :can-resize="controls.canResize.value"
      :syncs-clipboard="controls.syncsClipboard.value"
      :rate="controls.rate.value"
      :remote-text="controls.clipboard.remoteText.value"
      :clipboard-error="controls.clipboard.lastError.value"
      :fullscreen="controls.fullscreen.isFullscreen.value"
      @combo="controls.sendCombo"
      @toggle-fullscreen="controls.fullscreen.toggle"
      @send-clipboard="controls.clipboard.send"
      @type-text="controls.clipboard.type"
      @read-local="controls.pasteLocal"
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

    <StreamStatusBar
      :status="loaded ? 'ready' : status"
      :error="error"
      :reconnecting="reconnecting"
      can-reconnect
      @reconnect="onReconnect"
    />
    <div
      ref="container"
      class="relative min-h-0 flex-1 focus-visible:outline focus-visible:-outline-offset-2 focus-visible:outline-primary-500"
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
      <PanelLoader
        v-if="!loaded && status === 'connecting'"
        label="Connecting"
        class="absolute inset-0"
      />
      <p
        v-if="status === 'recording-unsupported'"
        class="p-4 text-sm text-amber-400"
        role="alert"
      >
        This connection requires recording, but your browser cannot capture the
        session. Connection blocked.
      </p>
      <p
        v-else-if="status === 'recording-failed'"
        class="p-4 text-sm text-amber-400"
        role="alert"
      >
        Recording could not start. Connection blocked.
      </p>
      <p
        v-else-if="status === 'auth-failed'"
        class="p-4 text-sm text-rose-300"
        role="alert"
      >
        Authentication with the remote desktop failed.
      </p>
      <p
        v-else-if="status === 'credentials-required'"
        class="p-4 text-sm text-amber-400"
        role="alert"
      >
        The remote desktop requires credentials that were not provided.
      </p>
      <p
        v-else-if="status === 'evicted'"
        class="p-4 text-sm text-surface-300"
        role="status"
      >
        Disconnected to save resources. Choose Reconnect to resume this desktop.
      </p>
      <p
        v-else-if="status === 'connection-lost'"
        class="p-4 text-sm text-rose-300"
        role="alert"
      >
        Connection to the remote desktop was lost.
      </p>
      <p
        v-else-if="status === 'disconnected'"
        class="p-4 text-sm text-surface-300"
        role="status"
      >
        The remote desktop ended the session. Choose Reconnect to open it again.
      </p>
      <p
        v-else-if="status === 'missing-route'"
        class="p-4 text-sm text-surface-400"
      >
        Remote desktop session is waiting for a stream route.
      </p>
    </div>
  </div>
</template>
