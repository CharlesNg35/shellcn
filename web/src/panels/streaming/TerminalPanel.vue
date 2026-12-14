<script setup lang="ts">
import {
  computed,
  nextTick,
  ref,
  shallowReactive,
  watch,
  type ComponentPublicInstance,
} from "vue";
import TabPanel from "primevue/tabpanel";
import TabPanels from "primevue/tabpanels";
import Tabs from "primevue/tabs";
import RecordingControls from "@/components/recordings/RecordingControls.vue";
import PanelError from "../shared/PanelError.vue";
import type { PanelProps } from "../core/types";
import { channelKey } from "@/api/dataSource";
import { useStreamChannelsStore } from "@/stores/streamChannels";
import type { ChannelStatus } from "@/stores/streamChannels";
import type { RecordingPolicy, TerminalPanelConfig } from "@/types/projection";
import { RecordingPolicy as RecordingPolicyEnum } from "@/types/projection";
import { useConfirmAction } from "@/composables/useConfirmAction";
import TerminalGridNode from "./terminal/TerminalGridNode.vue";
import TerminalPane from "./terminal/TerminalPane.vue";
import TerminalWorkspaceBar from "./terminal/TerminalWorkspaceBar.vue";
import TerminalBroadcastBanner from "./terminal/TerminalBroadcastBanner.vue";
import TerminalSnippetPalette from "./terminal/TerminalSnippetPalette.vue";
import {
  isMacPlatform,
  shortcutLabel,
  TerminalCommand,
} from "./terminal/keymap";
import { paneIds, type TerminalGridDirection } from "./terminal/gridLayout";
import { useTerminalPreferences } from "./terminal/preferences";
import {
  activeTab as currentTab,
  addTab,
  allPanes,
  closePane as closePaneIn,
  closeTab as closeTabIn,
  cyclePane,
  cycleTab,
  DEFAULT_MAX_PANES,
  focusPane as focusPaneIn,
  freshWorkspace,
  movePane,
  resizeSplit,
  selectTab,
  splitPane as splitPaneIn,
  tabOf,
  toggleMaximize,
  type DropSide,
  type TerminalWorkspace,
  type WorkspaceTabView,
} from "./terminal/workspace";
import { useTerminalWorkspaceStore } from "./terminal/workspaceStore";
import { SHELL_INTEGRATION } from "./terminal/osc7";

const props = defineProps<PanelProps>();
const streams = useStreamChannelsStore();
const store = useTerminalWorkspaceStore();
const prefs = useTerminalPreferences();
const { confirmDanger } = useConfirmAction();
const mac = isMacPlatform();

const cfg = computed(
  () => (props.config as TerminalPanelConfig | undefined) ?? {},
);
const maxPanes = computed(() =>
  Math.max(
    1,
    Math.min(
      DEFAULT_MAX_PANES,
      Math.floor(cfg.value.maxPanes || DEFAULT_MAX_PANES),
    ),
  ),
);
const paneConfig = computed<Record<string, unknown> & TerminalPanelConfig>(
  () => ({
    zoom: cfg.value.zoom,
    search: cfg.value.search,
    controls: cfg.value.controls,
    confirm: cfg.value.confirm,
    changes: cfg.value.changes,
    shell: cfg.value.shell,
  }),
);

const baseKey = computed(() =>
  props.source
    ? channelKey(props.connectionId, props.source, {
        resource: props.resource,
        record: props.record,
      })
    : null,
);

const ws = ref<TerminalWorkspace>(
  (baseKey.value && store.get(baseKey.value)) || freshWorkspace(),
);
watch(
  ws,
  (state) => {
    if (baseKey.value) store.save(baseKey.value, state);
  },
  { immediate: true },
);

const tab = computed(() => currentTab(ws.value));
const panes = computed(() => allPanes(ws.value));
const tabPanes = computed(() => paneIds(tab.value.layout));
const activePaneId = computed(() => tab.value.activePaneId);
const paneStatuses = ref<Record<string, ChannelStatus>>({});
const paneTitles = ref<Record<string, string>>({});
const paneColumns = ref<Record<string, number>>({});
const broadcastTabs = ref<Record<string, boolean>>({});
const broadcast = computed(
  () => !!broadcastTabs.value[tab.value.id] && tabPanes.value.length > 1,
);
const snippetsOpen = ref(false);
const recordingActive = ref(false);

const hosts = shallowReactive<Record<string, HTMLElement>>({});
interface PaneHandle {
  focus(): void;
  sendInput(data: string, pasted?: string): void;
  paste(text: string, run?: boolean): void;
}
const handles: Record<string, PaneHandle | undefined> = {};

function registerPane(
  paneId: string,
  el: Element | ComponentPublicInstance | null,
): void {
  if (el && "sendInput" in el) handles[paneId] = el as unknown as PaneHandle;
  else delete handles[paneId];
}

function registerHost(paneId: string, el: HTMLElement | null): void {
  if (el) hosts[paneId] = el;
  else if (hosts[paneId] && !hosts[paneId].isConnected) delete hosts[paneId];
}

function paneLabel(paneId: string): string {
  const owner = tabOf(ws.value, paneId);
  const index = owner ? paneIds(owner.layout).indexOf(paneId) : -1;
  return paneTitles.value[paneId] || `Shell ${index + 1}`;
}

const regionLabels = computed(() =>
  Object.fromEntries(panes.value.map((id) => [id, paneLabel(id)])),
);

function tone(status: ChannelStatus | undefined): WorkspaceTabView["tone"] {
  if (status === "open") return "ok";
  if (status === "connecting" || status === undefined) return "pending";
  return "down";
}

const tabViews = computed<WorkspaceTabView[]>(() =>
  ws.value.tabs.map((t, index) => {
    const ids = paneIds(t.layout);
    const tones = ids.map((id) => tone(paneStatuses.value[id]));
    return {
      id: t.id,
      title: paneTitles.value[t.activePaneId] || `Terminal ${index + 1}`,
      panes: ids.length,
      tone: tones.includes("down")
        ? "down"
        : tones.includes("pending")
          ? "pending"
          : "ok",
    };
  }),
);

const recordingPolicy = computed<RecordingPolicy>(
  () => props.recording?.policy ?? RecordingPolicyEnum.Disabled,
);
const showRecording = computed(
  () =>
    !!props.source && recordingPolicy.value !== RecordingPolicyEnum.Disabled,
);
// A recording captures one terminal session, so the workspace stays at one
// pane while it runs (or while the policy records every session).
const recordingLocksLayout = computed(
  () =>
    recordingPolicy.value === RecordingPolicyEnum.Auto || recordingActive.value,
);
const atCapacity = computed(() => panes.value.length >= maxPanes.value);
const canGrow = computed(
  () => !!props.source && !atCapacity.value && !recordingLocksLayout.value,
);
const growBlockedReason = computed(() => {
  if (recordingLocksLayout.value)
    return "Stop recording before opening more terminals.";
  if (atCapacity.value)
    return `This terminal allows ${maxPanes.value} session${maxPanes.value === 1 ? "" : "s"} at once.`;
  return null;
});
const recordingDisabledReason = computed(() =>
  panes.value.length === 1
    ? null
    : "Recording is unavailable when more than one terminal is open.",
);

function closeStream(paneId: string): void {
  if (baseKey.value) streams.close(`${baseKey.value}:${paneId}`);
  delete paneStatuses.value[paneId];
  delete paneTitles.value[paneId];
  delete paneColumns.value[paneId];
  delete hosts[paneId];
}

function update(next: TerminalWorkspace): void {
  const before = new Set(panes.value);
  ws.value = next;
  const after = new Set(allPanes(next));
  for (const id of before) if (!after.has(id)) closeStream(id);
  for (const id of Object.keys(broadcastTabs.value)) {
    if (!next.tabs.some((t) => t.id === id)) delete broadcastTabs.value[id];
  }
}

function focusActive(): void {
  const id = activePaneId.value;
  void nextTick(() => handles[id]?.focus());
}

function split(direction: TerminalGridDirection): void {
  if (!canGrow.value) return;
  update(splitPaneIn(ws.value, activePaneId.value, direction));
  focusActive();
}

function newTab(): void {
  if (!canGrow.value) return;
  update(addTab(ws.value));
  focusActive();
}

function closePane(paneId = activePaneId.value): void {
  update(closePaneIn(ws.value, paneId));
  focusActive();
}

function closeTab(tabId: string): void {
  const target = ws.value.tabs.find((t) => t.id === tabId);
  if (!target) return;
  const count = paneIds(target.layout).length;
  const close = () => {
    update(closeTabIn(ws.value, tabId));
    focusActive();
  };
  if (count < 2) {
    close();
    return;
  }
  confirmDanger({
    header: "Close terminal tab?",
    message: `This ends the ${count} shells in this tab.`,
    acceptLabel: "Close tab",
    accept: close,
  });
}

function onSelectTab(tabId: string): void {
  update(selectTab(ws.value, tabId));
  focusActive();
}

function onFocusPane(paneId: string): void {
  if (activePaneId.value === paneId && tab.value === tabOf(ws.value, paneId))
    return;
  ws.value = focusPaneIn(ws.value, paneId);
}

function onMove(paneId: string, targetId: string, side: DropSide): void {
  update(movePane(ws.value, paneId, targetId, side));
  focusActive();
}

function toggleBroadcast(): void {
  if (tabPanes.value.length < 2) return;
  broadcastTabs.value = {
    ...broadcastTabs.value,
    [tab.value.id]: !broadcastTabs.value[tab.value.id],
  };
}

function runCommand(command: TerminalCommand): void {
  switch (command) {
    case TerminalCommand.SplitRight:
      split("horizontal");
      return;
    case TerminalCommand.SplitDown:
      split("vertical");
      return;
    case TerminalCommand.ClosePane:
      closePane();
      return;
    case TerminalCommand.NextPane:
      ws.value = cyclePane(ws.value, 1);
      focusActive();
      return;
    case TerminalCommand.PreviousPane:
      ws.value = cyclePane(ws.value, -1);
      focusActive();
      return;
    case TerminalCommand.Maximize:
      ws.value = toggleMaximize(ws.value, activePaneId.value);
      focusActive();
      return;
    case TerminalCommand.NewTab:
      newTab();
      return;
    case TerminalCommand.NextTab:
      ws.value = cycleTab(ws.value, 1);
      focusActive();
      return;
    case TerminalCommand.PreviousTab:
      ws.value = cycleTab(ws.value, -1);
      focusActive();
      return;
    case TerminalCommand.Broadcast:
      toggleBroadcast();
      return;
    case TerminalCommand.Snippets:
      if (cfg.value.snippets) snippetsOpen.value = true;
      return;
    case TerminalCommand.ZoomIn:
      prefs.zoomBy(1);
      return;
    case TerminalCommand.ZoomOut:
      prefs.zoomBy(-1);
      return;
    case TerminalCommand.ZoomReset:
      prefs.resetZoom();
      return;
  }
}

function onPaneCommand(command: TerminalCommand): void {
  runCommand(command);
}

// What the user types in the active pane is mirrored raw into the tab's other
// panes, as with iTerm's "broadcast input": each pane's own shell decides what
// it means. It goes through each pane's input queue, so a pane still connecting
// gets all of it once open rather than whatever arrives after.
function onPaneInput(paneId: string, data: string, pasted?: string): void {
  if (!broadcast.value || paneId !== activePaneId.value) return;
  for (const other of tabPanes.value) {
    if (other !== paneId) handles[other]?.sendInput(data, pasted);
  }
}

const broadcastAnnouncement = ref("");
watch(broadcast, (on) => {
  broadcastAnnouncement.value = on
    ? `Broadcast on: typing goes to all ${tabPanes.value.length} panes`
    : "Broadcast off";
});

function onSnippet(text: string, run: boolean): void {
  handles[activePaneId.value]?.paste(text, run);
}

function setUpShellIntegration(): void {
  handles[activePaneId.value]?.paste(SHELL_INTEGRATION, true);
  focusActive();
}

function requestReset(): void {
  const count = panes.value.length;
  const reset = () => {
    update(freshWorkspace(ws.value.seq));
    broadcastTabs.value = {};
    focusActive();
  };
  if (count <= 1) {
    reset();
    return;
  }
  confirmDanger({
    header: "Reset terminal workspace?",
    message: `This closes all ${count} terminals and their sessions, then starts fresh.`,
    acceptLabel: "Reset",
    accept: reset,
  });
}

function shownLayout(tabId: string) {
  const t = ws.value.tabs.find((x) => x.id === tabId)!;
  return t.maximizedPaneId
    ? { type: "leaf" as const, id: t.maximizedPaneId }
    : t.layout;
}

watch(
  [baseKey, activePaneId],
  ([key, paneId]) => {
    if (key) streams.setPreferredTerminalTarget(key, paneId);
  },
  { immediate: true },
);
</script>

<template>
  <PanelError v-if="!source" message="No terminal stream route configured." />
  <Tabs
    v-else
    :value="ws.activeTabId"
    scrollable
    :pt="{
      root: 'flex h-full min-h-0 flex-col bg-surface-0 dark:bg-surface-950',
    }"
    @update:value="onSelectTab(String($event))"
  >
    <TerminalWorkspaceBar
      :tabs="tabViews"
      :active-tab-id="ws.activeTabId"
      :mac="mac"
      :can-add-tab="canGrow"
      :can-split="canGrow"
      :split-blocked-reason="growBlockedReason"
      :panes="tabPanes.length"
      :hidden-panes="tab.maximizedPaneId ? tabPanes.length - 1 : 0"
      :broadcast="broadcast"
      :snippets="!!cfg.snippets"
      :zoom="cfg.zoom === true"
      :font-size="prefs.fontSize.value"
      :columns="paneColumns[activePaneId]"
      @close="closeTab"
      @command="runCommand"
      @reset="requestReset"
      @shell-integration="setUpShellIntegration"
    >
      <template v-if="showRecording && recording" #recording>
        <RecordingControls
          :connection-id="connectionId"
          :source="source"
          :resource="resource"
          :descriptor="recording"
          :disabled-reason="recordingDisabledReason"
          :stream-status="paneStatuses[activePaneId]"
          @recording-change="recordingActive = $event"
        />
        <span
          class="mx-1 h-4 w-px bg-surface-200 dark:bg-surface-700"
          aria-hidden="true"
        />
      </template>
    </TerminalWorkspaceBar>
    <TerminalBroadcastBanner
      v-if="broadcast"
      :panes="tabPanes.length"
      :stop-shortcut="shortcutLabel(TerminalCommand.Broadcast, mac)"
      @stop="runCommand(TerminalCommand.Broadcast)"
    />
    <span class="sr-only" aria-live="assertive">{{
      broadcastAnnouncement
    }}</span>

    <TabPanels :pt="{ root: 'flex min-h-0 flex-1 flex-col' }">
      <TabPanel
        v-for="t in ws.tabs"
        :key="t.id"
        :value="t.id"
        :pt="{
          root: {
            class: [
              'min-h-0 flex-1 bg-surface-200 outline-none dark:bg-surface-800',
              { 'p-px': paneIds(t.layout).length > 1 && !t.maximizedPaneId },
            ],
          },
        }"
        tabindex="-1"
        data-terminal-tab-panel
      >
        <TerminalGridNode
          :node="shownLayout(t.id)"
          :active-pane-id="t.activePaneId"
          :split-sizes="t.splitSizes"
          :pane-titles="regionLabels"
          :register-host="registerHost"
          :broadcasting="!!broadcastTabs[t.id] && paneIds(t.layout).length > 1"
          @focus="onFocusPane"
          @resize="
            (splitId, sizes) => (ws = resizeSplit(ws, t.id, splitId, sizes))
          "
          @move="onMove"
        />
      </TabPanel>
    </TabPanels>
    <div class="hidden" aria-hidden="true">
      <template v-for="paneId in panes" :key="paneId">
        <Teleport :to="hosts[paneId] ?? 'body'" :disabled="!hosts[paneId]">
          <TerminalPane
            :ref="(el) => registerPane(paneId, el)"
            :connection-id="connectionId"
            :source="source"
            :resource="resource"
            :record="record"
            :config="paneConfig"
            :recording="null"
            :stream-key-suffix="paneId"
            :title="paneLabel(paneId)"
            :active="paneId === activePaneId"
            :autofocus="paneId === activePaneId"
            :pane-count="
              paneIds(tabOf(ws, paneId)?.layout ?? { type: 'leaf', id: paneId })
                .length
            "
            :maximized="tabOf(ws, paneId)?.maximizedPaneId === paneId"
            :broadcast-panes="
              broadcast && tabPanes.includes(paneId) ? tabPanes.length : 0
            "
            @pane-command="onPaneCommand"
            @input="(data, pasted) => onPaneInput(paneId, data, pasted)"
            @stream-status-change="paneStatuses[paneId] = $event"
            @title-change="paneTitles[paneId] = $event"
            @columns="paneColumns[paneId] = $event"
          />
        </Teleport>
      </template>
    </div>
    <TerminalSnippetPalette
      v-if="cfg.snippets"
      v-model:visible="snippetsOpen"
      :connection-id="connectionId"
      :config="cfg.snippets"
      :target="paneLabel(activePaneId)"
      :mac="mac"
      @insert="onSnippet"
      @update:visible="!$event && focusActive()"
    />
  </Tabs>
</template>
