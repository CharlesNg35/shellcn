<script setup lang="ts">
import {
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  reactive,
  ref,
  useId,
  watch,
} from "vue";
import Button from "primevue/button";
import { useTimeoutFn } from "@vueuse/core";
import ContextMenu from "primevue/contextmenu";
import Message from "primevue/message";
import Select from "primevue/select";
import type { MenuItem } from "primevue/menuitem";
import { useStream } from "@/composables/useStream";
import { useTheme } from "@/composables/useTheme";
import AppIcon from "@/components/AppIcon.vue";
import RecordingControls from "@/components/recordings/RecordingControls.vue";
import PanelLoader from "@/components/PanelLoader.vue";
import AppAlert from "@/components/AppAlert.vue";
import type { PanelProps } from "../core/types";
import type { DataSource, TerminalPanelConfig } from "@/types/projection";
import type { ChannelStatus } from "@/stores/streamChannels";
import { useStreamControls } from "../shared/useStreamControls";
import TerminalToolbar from "./terminal/TerminalToolbar.vue";
import TerminalSearchBar from "./terminal/TerminalSearchBar.vue";
import TerminalConnectionNotice from "./terminal/TerminalConnectionNotice.vue";
import { TerminalOutput, type FlowSignal } from "./terminal/flowControl";
import {
  isMacPlatform,
  PANE_COMMANDS,
  shortcutLabel,
  TerminalCommand,
  terminalShortcut,
} from "./terminal/keymap";
import { useTerminalPreferences } from "./terminal/preferences";
import { useXterm } from "./terminal/useXterm";
import { useTerminalSearch } from "./terminal/useTerminalSearch";
import { useTerminalClipboard } from "./terminal/useTerminalClipboard";
import { useCopyOnSelect } from "./terminal/useCopyOnSelect";
import { terminalTranscript } from "./terminal/bufferText";
import { exportText } from "../shared/exportData";
import { usePanelLive } from "@/composables/panelLifecycle";
import { useToast } from "primevue/usetoast";
import { useEventListener } from "@vueuse/core";
import { useConfirmAction } from "@/composables/useConfirmAction";
import { useAutoReconnect } from "./terminal/useAutoReconnect";
import { connectionState } from "./terminal/connectionState";
import { usePendingInput } from "./pendingInput";
import { pasteBytes, useUserInput } from "./terminal/useUserInput";

const props = withDefaults(
  defineProps<
    PanelProps & {
      streamKeySuffix?: string;
      recordingEnabled?: boolean;
      recordingDisabledReason?: string | null;
      autofocus?: boolean;
      paneCommands?: boolean;
      broadcastPanes?: number;
    }
  >(),
  {
    streamKeySuffix: undefined,
    recordingEnabled: true,
    recordingDisabledReason: null,
    autofocus: true,
    paneCommands: false,
    broadcastPanes: 0,
  },
);
const emit = defineEmits<{
  recordingChange: [recording: boolean];
  streamStatusChange: [status: ChannelStatus];
  paneCommand: [command: TerminalCommand];
  input: [data: string, pasted?: string];
}>();

const { isDark, theme } = useTheme();
const toast = useToast();
const mac = isMacPlatform();
const prefs = useTerminalPreferences();
const readerHintId = useId();
const screenReaderMode = computed(
  () => prefs.preferences.value.screenReaderMode,
);
const copyOnSelect = computed(() => prefs.preferences.value.copyOnSelect);

const cfg = computed(() => props.config as TerminalPanelConfig | undefined);
const zoomEnabled = computed(() => cfg.value?.zoom === true);
const searchEnabled = computed(() => cfg.value?.search === true);
const streamControls = computed(() => cfg.value?.controls ?? []);

// A reactive copy of the source so a control can change its params and
// reconnect, re-parameterizing the session.
const liveSource = reactive<DataSource>({
  routeId: props.source?.routeId ?? "",
  method: props.source?.method,
  params: { ...(props.source?.params ?? {}) },
});
const streamSource = props.source ? liveSource : undefined;

const {
  values: controlValues,
  options: controlOptions,
  load: loadControls,
  visible: controlVisible,
  applyTo: applyControls,
} = useStreamControls(props.connectionId, streamControls, {
  resource: props.resource,
  record: props.record,
});

const recording = computed(() => props.recording ?? null);
const showRecording = computed(
  () => !!recording.value && recording.value.policy !== "disabled",
);

const output = new TerminalOutput(sendFlowSignal);
const { status, error, closeCode, failureStatus, send, reconnect } = useStream(
  props.connectionId,
  streamSource,
  { resource: props.resource, record: props.record },
  (frame) => output.write(frame),
  { keySuffix: props.streamKeySuffix },
);
const input = usePendingInput(status, send);

function sendControl(payload: Record<string, unknown>): boolean {
  return send(`\0${JSON.stringify(payload)}`);
}
function sendFlowSignal(signal: FlowSignal): boolean {
  return status.value === "open" && sendControl({ type: signal });
}

const container = ref<HTMLElement | null>(null);
const columns = ref<number | undefined>();
const xterm = useXterm({
  container,
  output,
  fontSize: prefs.fontSize,
  fontFamily: prefs.fontFamily,
  display: prefs.display,
  dark: isDark,
  screenReaderMode,
  onData: (data) => {
    input.write(data);
    if (userInput.isUser(data)) {
      emit("input", data, userInput.pastedText() ?? undefined);
    }
  },
  onKey: handleKey,
  onResize: (cols) => {
    columns.value = cols;
    sendResize();
  },
});
const term = xterm.term;
const userInput = useUserInput(container, term);
const { confirmDanger } = useConfirmAction();
const search = useTerminalSearch(term, isDark);
const clipboard = useTerminalClipboard(
  term,
  () => (mac ? "⌘V" : shortcutLabel(TerminalCommand.Paste, false)),
  pasteText,
);

// Every paste goes through here, so it is known to be the user's and a
// multi-line one is confirmed before it runs in several shells at once.
function pasteText(text: string): void {
  if (!text) return;
  const panes = props.broadcastPanes;
  const lines = text.replace(/\r\n?/g, "\n").replace(/\n$/, "").split("\n");
  if (panes < 2 || !/[\r\n]/.test(text)) {
    userInput.paste(text);
    return;
  }
  confirmDanger({
    header: "Paste into every pane?",
    message: `Broadcast is on, so ${lines.length === 1 ? "this line" : `these ${lines.length} lines`} will be pasted into all ${panes} panes, where each may run as a command.`,
    acceptLabel: "Paste",
    accept: () => {
      userInput.paste(text);
      term.value?.focus();
    },
  });
}

useEventListener(
  container,
  "paste",
  (event: ClipboardEvent) => {
    const text = event.clipboardData?.getData("text/plain");
    if (text === undefined) return;
    event.preventDefault();
    event.stopPropagation();
    pasteText(text);
  },
  { capture: true },
);
useCopyOnSelect(container, term, copyOnSelect, (text) => {
  void clipboard.copySilently(text);
});
const searchBar = ref<InstanceType<typeof TerminalSearchBar> | null>(null);
const toolbar = ref<InstanceType<typeof TerminalToolbar> | null>(null);
const leaveShortcut = shortcutLabel(TerminalCommand.FocusToolbar, mac);

let lastSize = "";
function sendResize(): void {
  const t = term.value;
  if (!t || status.value !== "open") return;
  const size = `${t.cols}x${t.rows}:${theme.value}`;
  if (size === lastSize) return;
  if (
    sendControl({
      type: "resize",
      cols: t.cols,
      rows: t.rows,
      theme: theme.value,
    })
  ) {
    lastSize = size;
  }
}

const userReconnecting = ref(false);
const auto = useAutoReconnect({
  status,
  closeCode,
  failureStatus,
  busy: userReconnecting,
  reconnect: reconnectStream,
});
const state = computed(() =>
  connectionState({
    status: status.value,
    phase: auto.phase.value,
    secondsLeft: auto.secondsLeft.value,
    online: auto.online.value,
    closeCode: closeCode.value,
  }),
);
const hadSession = ref(false);
// A quick first connect should not flash a notice; a slow one gets feedback
// inside the terminal rather than only in the toolbar.
const slowOpen = ref(false);
const openingTimer = useTimeoutFn(() => (slowOpen.value = true), 500, {
  immediate: false,
});
watch(
  () => status.value === "connecting" && !hadSession.value,
  (waiting) => {
    if (waiting) {
      openingTimer.start();
      return;
    }
    openingTimer.stop();
    slowOpen.value = false;
  },
  { immediate: true },
);

async function reconnectStream(): Promise<void> {
  output.reset();
  await reconnect();
}

async function onReconnect(): Promise<void> {
  auto.cancel();
  userReconnecting.value = true;
  try {
    await reconnectStream();
  } finally {
    userReconnecting.value = false;
  }
}

// Switching a control reconnects into the new selection; reset the buffer so
// the previous session's output does not bleed into the new one.
async function onControlChange(): Promise<void> {
  applyControls(liveSource);
  term.value?.reset();
  hadSession.value = false;
  await onReconnect();
}

watch(
  status,
  (next, prev) => {
    emit("streamStatusChange", next);
    if (next !== "open") return;
    lastSize = "";
    if (hadSession.value && prev !== "open") {
      term.value?.write("\r\n\x1b[2m── reconnected ──\x1b[0m\r\n");
    }
    hadSession.value = true;
    void nextTick(() => {
      xterm.fit();
      sendResize();
    });
  },
  { immediate: true },
);
watch(theme, () => sendResize());

function commandEnabled(command: TerminalCommand): boolean {
  if (PANE_COMMANDS.has(command)) return props.paneCommands;
  if (command === TerminalCommand.Find) return searchEnabled.value;
  if (
    command === TerminalCommand.ZoomIn ||
    command === TerminalCommand.ZoomOut ||
    command === TerminalCommand.ZoomReset
  ) {
    return zoomEnabled.value;
  }
  return true;
}

function handleKey(event: KeyboardEvent): boolean {
  const command = terminalShortcut(event, mac);
  if (!command || !commandEnabled(command)) return true;
  // The browser's own Ctrl+Shift+V fires a paste event xterm already handles,
  // without a clipboard permission prompt.
  if (command === TerminalCommand.Paste) return false;
  event.preventDefault();
  void runCommand(command);
  return false;
}

async function runCommand(command: TerminalCommand): Promise<void> {
  if (PANE_COMMANDS.has(command)) {
    emit("paneCommand", command);
    return;
  }
  switch (command) {
    case TerminalCommand.Find:
      if (search.open.value) await searchBar.value?.focus();
      else await search.show();
      return;
    case TerminalCommand.Copy:
      await clipboard.copy();
      break;
    case TerminalCommand.Paste:
      await clipboard.paste();
      break;
    case TerminalCommand.Clear:
      term.value?.clear();
      break;
    case TerminalCommand.SaveOutput:
      saveOutput();
      break;
    case TerminalCommand.ZoomIn:
      prefs.zoomBy(1);
      break;
    case TerminalCommand.ZoomOut:
      prefs.zoomBy(-1);
      break;
    case TerminalCommand.ZoomReset:
      prefs.resetZoom();
      break;
    case TerminalCommand.FocusToolbar:
      toolbar.value?.focus();
      return;
  }
  term.value?.focus();
}

const panelLive = usePanelLive();
function saveOutput(): void {
  const text = term.value ? terminalTranscript(term.value) : "";
  if (!text) {
    toast.add({
      severity: "info",
      summary: "Nothing to save",
      detail: "The terminal has no output yet.",
      life: 2500,
    });
    return;
  }
  exportText(panelLive.title.value || "terminal", text);
}

function closeSearch(): void {
  search.hide();
  term.value?.focus();
}

const contextMenu = ref<InstanceType<typeof ContextMenu> | null>(null);
const contextItems = computed<MenuItem[]>(() => [
  {
    label: "Copy",
    icon: "copy",
    command: () => void runCommand(TerminalCommand.Copy),
  },
  {
    label: "Paste",
    icon: "clipboard-paste",
    visible: clipboard.canRead.value,
    command: () => void runCommand(TerminalCommand.Paste),
  },
  {
    label: "Select all",
    icon: "text-select",
    command: () => term.value?.selectAll(),
  },
  { separator: true },
  {
    label: "Find…",
    icon: "search",
    visible: searchEnabled.value,
    command: () => void runCommand(TerminalCommand.Find),
  },
  {
    label: "Clear",
    icon: "eraser",
    command: () => void runCommand(TerminalCommand.Clear),
  },
  {
    label: "Save output",
    icon: "file-down",
    command: () => void runCommand(TerminalCommand.SaveOutput),
  },
]);
// Without a secure context the async clipboard API is missing, so the browser's
// own menu (whose Copy and Paste act on xterm's selection textarea) stays.
function onContextMenu(event: MouseEvent): void {
  if (!term.value || globalThis.isSecureContext !== true) return;
  event.preventDefault();
  contextMenu.value?.show(event);
}

onMounted(() => {
  void loadControls();
  void xterm.mount().then(() => {
    columns.value = term.value?.cols;
    if (props.autofocus) term.value?.focus();
    if (searchEnabled.value) void search.preload();
  });
});
// Focus sits on xterm's helper textarea, and screen readers announce the
// focused element's description, not one on an ancestor.
watch(
  [term, screenReaderMode],
  ([t, readerMode]) => {
    const input = t?.textarea;
    if (!input) return;
    if (readerMode) input.removeAttribute("aria-describedby");
    else input.setAttribute("aria-describedby", readerHintId);
  },
  { immediate: true },
);
watch(searchEnabled, (enabled) => {
  if (enabled) void search.preload();
  else if (search.open.value) closeSearch();
});
onBeforeUnmount(() => output.dispose());

// Broadcast input meant for a session that has since ended would run in
// whichever shell replaces it, so it is dropped rather than queued. Only the
// mirrored input is dropped: what the user types here still reaches the next
// session. A paste is framed for this terminal's own paste mode.
const missedBroadcast = ref(false);
function receiveBroadcast(data: string, pasted?: string): void {
  if (hadSession.value && status.value !== "open") {
    missedBroadcast.value = true;
    return;
  }
  const t = term.value;
  input.write(
    pasted !== undefined && t
      ? pasteBytes(pasted, t.modes.bracketedPasteMode)
      : data,
  );
}
watch(status, (next) => {
  if (next === "open") missedBroadcast.value = false;
});

defineExpose({
  focus: () => term.value?.focus(),
  sendInput: receiveBroadcast,
});
</script>

<template>
  <div
    class="flex h-full min-h-0 flex-col bg-surface-0 text-surface-800 dark:bg-surface-950 dark:text-surface-100"
  >
    <TerminalToolbar
      ref="toolbar"
      :state="state"
      :reason="error"
      :font-size="prefs.fontSize.value"
      :zoom-enabled="zoomEnabled"
      :search-enabled="searchEnabled"
      :search-open="search.open.value"
      :mac="mac"
      :can-paste="clipboard.canRead.value"
      :columns="columns"
      :pane-commands="paneCommands"
      :broadcasting="broadcastPanes > 0"
      @command="runCommand"
      @reconnect="onReconnect"
    >
      <template #controls>
        <template v-for="ctrl in streamControls" :key="ctrl.param">
          <Select
            v-if="controlVisible(ctrl.param)"
            v-model="controlValues[ctrl.param]"
            :options="controlOptions[ctrl.param] ?? []"
            option-label="label"
            option-value="value"
            :placeholder="ctrl.label"
            :aria-label="ctrl.label"
            size="small"
            class="h-7 w-40 max-w-full min-w-0"
            @change="onControlChange"
          />
        </template>
      </template>
      <template v-if="showRecording && source" #recording>
        <RecordingControls
          :connection-id="connectionId"
          :source="source"
          :resource="resource"
          :descriptor="recording!"
          :disabled-reason="recordingEnabled ? null : recordingDisabledReason"
          :stream-status="status"
          @recording-change="emit('recordingChange', $event)"
        />
      </template>
    </TerminalToolbar>

    <AppAlert
      v-if="missedBroadcast || input.discarding.value"
      tone="warning"
      class="rounded-none"
      :title="
        missedBroadcast
          ? 'Broadcast input not delivered'
          : 'Input discarded while connecting'
      "
    >
      <template v-if="missedBroadcast">
        This pane's session is not connected, so input broadcast from another
        pane was not sent to it. Reconnecting starts a fresh shell.
      </template>
      <template v-else>
        Too much was typed before the session opened. Type again once it is
        connected.
      </template>
    </AppAlert>

    <div class="relative min-h-0 flex-1">
      <PanelLoader
        v-if="xterm.loading.value && !xterm.failed.value"
        label="Loading terminal"
        class="absolute inset-0"
      />
      <Transition
        enter-active-class="motion-safe:transition-opacity motion-safe:duration-200"
        enter-from-class="opacity-0"
        leave-active-class="motion-safe:transition-opacity motion-safe:duration-150"
        leave-to-class="opacity-0"
      >
        <div
          v-if="slowOpen && !xterm.loading.value"
          class="pointer-events-none absolute inset-x-0 top-6 z-10 flex justify-center"
          data-test="terminal-opening"
          aria-hidden="true"
        >
          <span
            class="flex items-center gap-2 rounded-full border border-surface-200 bg-surface-0/90 px-3 py-1 text-xs text-surface-600 shadow-sm dark:border-surface-700 dark:bg-surface-900/90 dark:text-surface-300"
          >
            <span
              class="h-1.5 w-1.5 rounded-full bg-amber-400 motion-safe:animate-pulse"
            />
            Opening session…
          </span>
        </div>
      </Transition>
      <div
        v-if="xterm.failed.value"
        class="absolute inset-0 z-10 flex items-center justify-center p-4"
      >
        <Message severity="error" class="max-w-md">
          <div class="flex flex-col gap-2">
            <span role="alert">The terminal failed to load.</span>
            <Button
              type="button"
              size="small"
              label="Retry"
              class="self-start"
              @click="xterm.mount"
            />
          </div>
        </Message>
      </div>
      <div
        ref="container"
        role="application"
        aria-label="Terminal session"
        aria-roledescription="terminal"
        :aria-describedby="screenReaderMode ? undefined : readerHintId"
        class="xterm-host absolute inset-0 overflow-hidden py-1 pl-2"
        @contextmenu="onContextMenu"
      />
      <p v-if="!screenReaderMode" :id="readerHintId" class="sr-only">
        Screen reader mode is off, so terminal output is not read aloud. Turn it
        on in Terminal settings. Press {{ leaveShortcut }} to move from the
        terminal to its toolbar.
      </p>
      <TerminalSearchBar
        v-if="search.open.value"
        ref="searchBar"
        v-model:query="search.query.value"
        v-model:options="search.options.value"
        :matches="search.matches.value"
        :error="search.error.value"
        :busy="search.probing.value"
        class="absolute top-2 right-4 z-20"
        @next="search.next"
        @previous="search.previous"
        @close="closeSearch"
      />
      <div
        v-if="state.blocking"
        class="pointer-events-none absolute inset-x-0 bottom-4 z-20 flex justify-center"
      >
        <TerminalConnectionNotice
          :state="state"
          :phase="auto.phase.value"
          :reason="error"
          :busy="userReconnecting"
          @reconnect="onReconnect"
          @cancel="auto.cancel"
        />
      </div>
    </div>
    <ContextMenu ref="contextMenu" :model="contextItems">
      <template #itemicon="{ item }">
        <AppIcon
          v-if="typeof item.icon === 'string'"
          :icon="{ type: 'lucide', value: item.icon }"
          :size="14"
        />
      </template>
    </ContextMenu>
  </div>
</template>
