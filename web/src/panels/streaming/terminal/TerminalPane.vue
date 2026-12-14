<script setup lang="ts">
import { utf8Length } from "@/lib/utf8";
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
import {
  useDebounceFn,
  useElementSize,
  useElementVisibility,
} from "@vueuse/core";
import ContextMenu from "primevue/contextmenu";
import Message from "primevue/message";
import Select from "primevue/select";
import type { MenuItem } from "primevue/menuitem";
import { useStream } from "@/composables/useStream";
import { useSlowFlag } from "@/composables/useSlowFlag";
import ActionConfirmDialog from "../../shared/ActionConfirmDialog.vue";
import { TERMINAL_CONFIRM_OSC, useTerminalConfirm } from "./useTerminalConfirm";
import { TERMINAL_CHANGED_OSC, terminalChanged } from "./terminalChanged";
import { useTheme } from "@/composables/useTheme";
import AppIcon from "@/components/AppIcon.vue";
import PanelLoader from "@/components/PanelLoader.vue";
import AppAlert from "@/components/AppAlert.vue";
import type { PanelProps } from "../../core/types";
import type { DataSource, TerminalPanelConfig } from "@/types/projection";
import type { ChannelStatus } from "@/stores/streamChannels";
import { useStreamControls } from "../../shared/useStreamControls";
import TerminalToolbar from "./TerminalToolbar.vue";
import TerminalSearchBar from "./TerminalSearchBar.vue";
import TerminalConnectionNotice from "./TerminalConnectionNotice.vue";
import { TerminalOutput, type FlowSignal } from "./flowControl";
import {
  isMacPlatform,
  PANE_COMMANDS,
  shortcutLabel,
  TerminalCommand,
  terminalShortcut,
} from "./keymap";
import { useTerminalPreferences } from "./preferences";
import { useXterm } from "./useXterm";
import { OSC_FOLDER, parseOsc7, SHELL_INTEGRATION } from "./osc7";
import { folderKey, useShellFolderStore } from "@/stores/shellFolders";
import { isLayoutDragging, onLayoutDragEnd } from "@/lib/layoutDrag";
import { useTerminalSearch } from "./useTerminalSearch";
import { useTerminalClipboard } from "./useTerminalClipboard";
import { useCopyOnSelect } from "./useCopyOnSelect";
import { terminalTranscript } from "./bufferText";
import { exportText } from "../../shared/exportData";
import { usePanelLive } from "@/composables/panelLifecycle";
import { useToast } from "primevue/usetoast";
import { useEventListener } from "@vueuse/core";
import { useConfirmAction } from "@/composables/useConfirmAction";
import { useAutoReconnect } from "./useAutoReconnect";
import { connectionState } from "./connectionState";
import { usePendingInput } from "../pendingInput";
import { pasteBytes, useUserInput } from "./useUserInput";

// A pane re-attached to its live session (moved, or restored after the panel
// was evicted) replays at most this much recent output.
const TERMINAL_REPLAY_BYTES = 512 * 1024;

const props = withDefaults(
  defineProps<
    PanelProps & {
      streamKeySuffix?: string;
      title?: string;
      autofocus?: boolean;
      active?: boolean;
      paneCount?: number;
      maximized?: boolean;
      broadcastPanes?: number;
    }
  >(),
  {
    streamKeySuffix: undefined,
    title: "Terminal",
    autofocus: true,
    active: true,
    paneCount: 1,
    maximized: false,
    broadcastPanes: 0,
  },
);
const emit = defineEmits<{
  streamStatusChange: [status: ChannelStatus];
  paneCommand: [command: TerminalCommand];
  input: [data: string, pasted?: string];
  titleChange: [title: string];
  columns: [cols: number];
}>();

const { isDark, theme } = useTheme();
const toast = useToast();
const mac = isMacPlatform();
const prefs = useTerminalPreferences();
const shellFolders = useShellFolderStore();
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

const output = new TerminalOutput(sendFlowSignal, (bytes) =>
  sendControl({ type: "ack", bytes }),
);
const { status, error, closeCode, failureStatus, send, reconnect } = useStream(
  props.connectionId,
  streamSource,
  { resource: props.resource, record: props.record },
  (data, frame) => output.write(data, frame),
  {
    keySuffix: props.streamKeySuffix,
    replayBytes: TERMINAL_REPLAY_BYTES,
    measure: utf8Length,
  },
);
const input = usePendingInput(status, send);

function sendControl(payload: Record<string, unknown>): boolean {
  return send(`\0${JSON.stringify(payload)}`);
}
function sendFlowSignal(signal: FlowSignal): boolean {
  return status.value === "open" && sendControl({ type: signal });
}

const confirm = useTerminalConfirm(
  computed(() => status.value === "open"),
  sendControl,
);

const container = ref<HTMLElement | null>(null);
// A terminal in a hidden tab or pane keeps its session but takes its output
// slowly, so it cannot starve the one being watched.
const onScreen = useElementVisibility(container, { initialValue: true });
watch(onScreen, (visible) => output.setVisible(visible), { immediate: true });
// Unlike hadSession, a control switch does not reset this: the pane did reach
// the server once.
const everOpened = ref(false);
// A small pane gets the one-line notice, with the details in a tooltip.
const { width: paneWidth, height: paneHeight } = useElementSize(container);
const compactNotice = computed(
  () =>
    (paneWidth.value > 0 && paneWidth.value < 320) ||
    (paneHeight.value > 0 && paneHeight.value < 170),
);
function oscHandlers(): Record<number, (data: string) => boolean> {
  const handlers: Record<number, (data: string) => boolean> = {
    [OSC_FOLDER]: (data) => {
      const folder = parseOsc7(data);
      if (folder)
        shellFolders.report(
          folderKey(props.connectionId, props.resource),
          folder,
        );
      return true;
    },
  };
  if (cfg.value?.confirm) handlers[TERMINAL_CONFIRM_OSC] = confirm.handle;
  if (cfg.value?.changes)
    handlers[TERMINAL_CHANGED_OSC] = terminalChanged(
      () => props.connectionId,
      () => props.source?.routeId ?? "",
    );
  return handlers;
}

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
    emit("columns", cols);
    if (!isLayoutDragging()) scheduleResize();
  },
  onTitle: (title) => emit("titleChange", title),
  osc: oscHandlers(),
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
// multi-line one is confirmed before it runs in several shells at once. `run`
// presses Enter after it, as running a snippet does.
function pasteText(text: string, run = false): void {
  if (!text) return;
  const deliver = () => {
    userInput.paste(text);
    if (run) userInput.type("\r");
    term.value?.focus();
  };
  const panes = props.broadcastPanes;
  const lines = text.replace(/\r\n?/g, "\n").replace(/\n$/, "").split("\n");
  if (panes < 2 || (!run && !/[\r\n]/.test(text))) {
    deliver();
    return;
  }
  confirmDanger({
    header: run ? "Run in every pane?" : "Paste into every pane?",
    message: run
      ? `Broadcast is on, so this will run in all ${panes} panes.`
      : `Broadcast is on, so ${lines.length === 1 ? "this line" : `these ${lines.length} lines`} will be pasted into all ${panes} panes, where each may run as a command.`,
    acceptLabel: run ? "Run" : "Paste",
    accept: deliver,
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

// The terminal refits on every frame of a divider drag, but the remote side
// gets its size once, when the drag ends, so shells and full-screen programs
// are not made to redraw mid-drag. Other resizes (the window) settle first.
const scheduleResize = useDebounceFn(() => sendResize(), 120, {
  maxWait: 500,
});
const stopDragEnd = onLayoutDragEnd(() => {
  xterm.fit();
  sendResize();
});
onBeforeUnmount(stopDragEnd);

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
    neverConnected: !everOpened.value,
  }),
);
const hadSession = ref(false);
// A quick first connect should not flash a notice; a slow one gets feedback
// inside the terminal rather than only in the toolbar.
const slowOpen = useSlowFlag(
  () => status.value === "connecting" && !hadSession.value,
  500,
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
    everOpened.value = true;
    lastSize = "";
    if (hadSession.value && prev !== "open") {
      term.value?.write("\r\n\x1b[2m── reconnected ──\x1b[0m\r\n");
    }
    // A new shell, not one this pane re-attached to after a remount.
    // Only into a stream its plugin declares a POSIX shell (never a device
    // CLI or a database console), and to this pane's channel only: it is
    // neither broadcast nor focused.
    if (
      prev !== undefined &&
      prev !== "open" &&
      cfg.value?.shell === "posix" &&
      prefs.preferences.value.shellIntegration
    )
      input.write(`${SHELL_INTEGRATION}\r`);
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
  if (PANE_COMMANDS.has(command)) return true;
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
    label: "Split right",
    icon: "columns-2",
    command: () => void runCommand(TerminalCommand.SplitRight),
  },
  {
    label: "Split down",
    icon: "rows-2",
    command: () => void runCommand(TerminalCommand.SplitDown),
  },
  {
    label: props.maximized ? "Restore pane" : "Maximize pane",
    icon: props.maximized ? "minimize-2" : "maximize-2",
    visible: props.paneCount > 1,
    command: () => void runCommand(TerminalCommand.Maximize),
  },
  {
    label: "Close pane",
    icon: "x",
    visible: props.paneCount > 1,
    command: () => void runCommand(TerminalCommand.ClosePane),
  },
  { separator: true },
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
    if (term.value) emit("columns", term.value.cols);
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
  paste: (text: string, run = false) => pasteText(text, run),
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
      :search-enabled="searchEnabled"
      :search-open="search.open.value"
      :mac="mac"
      :can-paste="clipboard.canRead.value"
      :title="title"
      :active="active"
      :pane-count="paneCount"
      :maximized="maximized"
      :broadcasting="broadcastPanes > 0"
      :notice-shown="state.blocking"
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
      <!-- The padding sits outside the element xterm measures: FitAddon sizes
           the grid from its parent's computed box, which would include it. -->
      <div class="absolute inset-0 pt-1.5 pr-0.5 pb-1 pl-2.5">
        <div
          ref="container"
          role="application"
          aria-label="Terminal session"
          aria-roledescription="terminal"
          :aria-describedby="screenReaderMode ? undefined : readerHintId"
          class="xterm-host h-full w-full overflow-hidden"
          @contextmenu="onContextMenu"
        />
      </div>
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
        class="pointer-events-none absolute inset-x-0 z-20 flex justify-center"
        :class="compactNotice ? 'bottom-2 px-2' : 'bottom-4'"
      >
        <TerminalConnectionNotice
          :state="state"
          :phase="auto.phase.value"
          :reason="error"
          :busy="userReconnecting"
          :compact="compactNotice"
          @reconnect="onReconnect"
          @cancel="auto.cancel"
        />
      </div>
    </div>
    <ActionConfirmDialog
      v-if="cfg?.confirm"
      :action="confirm.action.value"
      :view="confirm.view.value"
      :busy="false"
      :error="null"
      :connection-id="connectionId"
      :resource="null"
      :record="null"
      @submit="confirm.answer(true)"
      @cancel="confirm.answer(false)"
    />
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
