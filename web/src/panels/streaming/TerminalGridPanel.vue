<script setup lang="ts">
import {
  computed,
  nextTick,
  ref,
  shallowReactive,
  watch,
  type ComponentPublicInstance,
} from "vue";
import Button from "primevue/button";
import Tag from "primevue/tag";
import Tooltip from "primevue/tooltip";
import AppIcon from "@/components/AppIcon.vue";
import RecordingControls from "@/components/recordings/RecordingControls.vue";
import PanelError from "../shared/PanelError.vue";
import type { PanelProps } from "../core/types";
import { channelKey } from "@/api/dataSource";
import { useStreamChannelsStore } from "@/stores/streamChannels";
import type { ChannelStatus } from "@/stores/streamChannels";
import type {
  RecordingPolicy,
  TerminalGridPanelConfig,
  TerminalPanelConfig,
} from "@/types/projection";
import { RecordingPolicy as RecordingPolicyEnum } from "@/types/projection";
import { useConfirmAction } from "@/composables/useConfirmAction";
import TerminalGridNode from "./TerminalGridNode.vue";
import TerminalPanel from "./TerminalPanel.vue";
import {
  isMacPlatform,
  shortcutLabel,
  TerminalCommand,
} from "./terminal/keymap";
import {
  leafNode,
  paneIds as collectPaneIds,
  removeLeaf,
  splitSpecs,
  splitTree,
  squarestDirection,
  TerminalGridDirection,
  type TerminalGridLayoutNode,
} from "./terminal/gridLayout";
import {
  freshGridState,
  useTerminalGridStore,
  type TerminalGridState,
} from "./terminal/gridState";

const TerminalGridAutoDirection = "auto" as const;

const props = defineProps<PanelProps>();
const streams = useStreamChannelsStore();
const gridStore = useTerminalGridStore();
const { confirmDanger } = useConfirmAction();
const vTooltip = Tooltip;

const cfg = computed(
  () => (props.config as TerminalGridPanelConfig | undefined) ?? {},
);
const maxPanes = computed(() =>
  Math.max(1, Math.min(12, Math.floor(cfg.value.maxPanes ?? 6))),
);
const defaultPanes = computed(() =>
  Math.max(
    1,
    Math.min(maxPanes.value, Math.floor(cfg.value.defaultPanes ?? 1)),
  ),
);
const terminalConfig = computed<Record<string, unknown> & TerminalPanelConfig>(
  () => ({
    zoom: cfg.value.zoom,
    search: cfg.value.search,
  }),
);

const terminalBaseKey = computed(() =>
  props.source
    ? channelKey(props.connectionId, props.source, {
        resource: props.resource,
        record: props.record,
      })
    : null,
);

const restored = terminalBaseKey.value
  ? gridStore.get(terminalBaseKey.value)
  : undefined;
const initial = restored ?? freshGridState();
let seq = initial.seq;
const layout = ref<TerminalGridLayoutNode>(initial.layout);
const activePaneId = ref(initial.activePaneId);
const splitSizes = ref<Record<string, number[]>>(initial.splitSizes);
const paneStatuses = ref<Record<string, ChannelStatus>>({});
const recordingActive = ref(false);
const root = ref<HTMLElement | null>(null);
const hosts = shallowReactive<Record<string, HTMLElement>>({});
interface PaneTerminal {
  focus(): void;
  sendInput(data: string, pasted?: string): void;
}
const terminals: Record<string, PaneTerminal | undefined> = {};
const broadcast = ref(false);
const broadcastAnnouncement = ref("");
const mac = isMacPlatform();

function registerTerminal(
  paneId: string,
  el: Element | ComponentPublicInstance | null,
): void {
  if (el && "sendInput" in el)
    terminals[paneId] = el as unknown as PaneTerminal;
  else delete terminals[paneId];
}

function registerHost(paneId: string, el: HTMLElement | null): void {
  if (el) hosts[paneId] = el;
  else if (hosts[paneId] && !hosts[paneId].isConnected) delete hosts[paneId];
}

function nextLeaf(): TerminalGridLayoutNode {
  seq += 1;
  return leafNode(seq);
}

const panes = computed(() => collectPaneIds(layout.value));
const paneCount = computed(() => panes.value.length);
const singlePane = computed(() => paneCount.value === 1);
const canClose = computed(() => paneCount.value > 1);
const paneTitles = computed(() =>
  Object.fromEntries(
    panes.value.map((id, index) => [id, `Terminal ${index + 1}`]),
  ),
);
const activePaneLabel = computed(
  () => paneTitles.value[activePaneId.value] ?? "Terminal",
);
const recordingPolicy = computed<RecordingPolicy>(
  () => props.recording?.policy ?? RecordingPolicyEnum.Disabled,
);
const showRecording = computed(
  () =>
    props.source && props.recording?.policy !== RecordingPolicyEnum.Disabled,
);
const recordingBlocksLayout = computed(
  () =>
    recordingPolicy.value === RecordingPolicyEnum.Auto || recordingActive.value,
);
const canSplit = computed(
  () => paneCount.value < maxPanes.value && !recordingBlocksLayout.value,
);
const recordingDisabledReason = computed(() =>
  singlePane.value
    ? null
    : "Recording is unavailable when multiple terminal panes are open.",
);
const activeStreamStatus = computed(
  () => paneStatuses.value[activePaneId.value],
);

function tooltip(value: string, blockedReason?: string) {
  return {
    value: blockedReason && recordingBlocksLayout.value ? blockedReason : value,
    showDelay: 300,
  };
}
const splitBlocked = "Stop recording before splitting terminal panes.";
const layoutBlocked = "Stop recording before changing terminal layout.";

function paneDirection(paneId: string) {
  const el = root.value?.querySelector<HTMLElement>(
    `[data-pane-id="${paneId}"]`,
  );
  if (!el) return TerminalGridDirection.Horizontal;
  const rect = el.getBoundingClientRect();
  return squarestDirection(rect.width, rect.height);
}

function closePaneStream(paneId: string): void {
  if (!terminalBaseKey.value) return;
  streams.close(`${terminalBaseKey.value}:${paneId}`);
}

function splitPane(
  paneId = activePaneId.value,
  direction:
    | TerminalGridDirection
    | typeof TerminalGridAutoDirection = TerminalGridAutoDirection,
): void {
  if (!props.source || !canSplit.value) return;
  const resolved =
    direction === TerminalGridAutoDirection ? paneDirection(paneId) : direction;
  const next = nextLeaf();
  layout.value = splitTree(layout.value, paneId, resolved, next);
  activePaneId.value = next.id;
}

function closePane(paneId = activePaneId.value): void {
  if (!canClose.value) return;
  const index = panes.value.indexOf(paneId);
  closePaneStream(paneId);
  const next = removeLeaf(layout.value, paneId);
  if (!next) return;
  layout.value = next;
  if (!panes.value.includes(activePaneId.value)) {
    const list = panes.value;
    focusPane(list[Math.min(Math.max(index, 0), list.length - 1)] ?? "");
  }
}

function focusPane(paneId: string): void {
  activePaneId.value = paneId;
  void nextTick(() => terminals[paneId]?.focus());
}

function cyclePane(step: number): void {
  const list = panes.value;
  const index = list.indexOf(activePaneId.value);
  focusPane(list[(index + step + list.length) % list.length]);
}

function onPaneCommand(command: TerminalCommand): void {
  switch (command) {
    case TerminalCommand.SplitRight:
      splitPane(activePaneId.value, TerminalGridDirection.Horizontal);
      return;
    case TerminalCommand.SplitDown:
      splitPane(activePaneId.value, TerminalGridDirection.Vertical);
      return;
    case TerminalCommand.ClosePane:
      closePane(activePaneId.value);
      return;
    case TerminalCommand.NextPane:
      cyclePane(1);
      return;
    case TerminalCommand.PreviousPane:
      cyclePane(-1);
      return;
    case TerminalCommand.Broadcast:
      toggleBroadcast();
  }
}

function toggleBroadcast(): void {
  broadcast.value = !broadcast.value && !singlePane.value;
}

// What the user types in the active pane is mirrored raw into every other pane,
// as with iTerm's "broadcast input": each pane's own shell decides what it
// means. It goes through each pane's input queue, so a pane still connecting
// gets all of it once open rather than whatever arrives after.
function onPaneInput(paneId: string, data: string, pasted?: string): void {
  if (!broadcast.value || paneId !== activePaneId.value) return;
  for (const other of panes.value) {
    if (other !== paneId) terminals[other]?.sendInput(data, pasted);
  }
}

watch(singlePane, (single) => {
  if (single) broadcast.value = false;
});
watch(broadcast, (on) => {
  broadcastAnnouncement.value = on
    ? `Broadcast on: typing goes to all ${paneCount.value} panes`
    : "Broadcast off";
});

const keys = {
  splitRight: shortcutLabel(TerminalCommand.SplitRight, mac),
  splitDown: shortcutLabel(TerminalCommand.SplitDown, mac),
  closePane: shortcutLabel(TerminalCommand.ClosePane, mac),
};
const broadcastLabel = `Broadcast input (${shortcutLabel(TerminalCommand.Broadcast, mac)})`;

function requestReset(): void {
  if (recordingBlocksLayout.value) return;
  if (paneCount.value <= 1) {
    resetLayout();
    return;
  }
  confirmDanger({
    header: "Reset terminal workspace?",
    message: `This closes all ${paneCount.value} panes and their sessions, then starts fresh.`,
    acceptLabel: "Reset",
    accept: () => resetLayout(),
  });
}

function applyDefaultPanes(): void {
  for (let i = 1; i < defaultPanes.value; i += 1) {
    splitPane(
      activePaneId.value,
      i % 2 === 0
        ? TerminalGridDirection.Vertical
        : TerminalGridDirection.Horizontal,
    );
  }
}

function resetLayout(): void {
  if (recordingBlocksLayout.value) return;
  for (const paneId of panes.value) closePaneStream(paneId);
  // A fresh id, so no pane of the old layout is reused with its closed stream.
  const first = nextLeaf();
  splitSizes.value = {};
  paneStatuses.value = {};
  layout.value = first;
  activePaneId.value = first.id;
  applyDefaultPanes();
}

if (!restored) applyDefaultPanes();

function onResize(splitId: string, sizes: number[]): void {
  splitSizes.value = { ...splitSizes.value, [splitId]: sizes };
}

function onPaneStatusChange(paneId: string, status: ChannelStatus): void {
  paneStatuses.value = { ...paneStatuses.value, [paneId]: status };
}

watch(
  layout,
  () => {
    const specs = splitSpecs(layout.value);
    splitSizes.value = Object.fromEntries(
      Object.entries(splitSizes.value).filter(
        ([splitId, sizes]) => specs[splitId] === sizes.length,
      ),
    );
  },
  { deep: true },
);

watch(
  [layout, activePaneId, splitSizes],
  () => {
    if (!terminalBaseKey.value) return;
    const state: TerminalGridState = {
      layout: layout.value,
      seq,
      activePaneId: activePaneId.value,
      splitSizes: splitSizes.value,
    };
    gridStore.save(terminalBaseKey.value, state);
  },
  { immediate: true, deep: true },
);

watch(
  [terminalBaseKey, activePaneId],
  ([baseKey, paneId]) => {
    if (baseKey) streams.setPreferredTerminalTarget(baseKey, paneId);
  },
  { immediate: true },
);
</script>

<template>
  <PanelError v-if="!source" message="No terminal stream route configured." />
  <div
    v-else
    ref="root"
    class="flex h-full min-h-0 flex-col bg-surface-0 dark:bg-surface-950"
  >
    <div
      class="flex min-h-8 items-center gap-2 border-b border-surface-200 bg-surface-0 px-2 py-0.5 dark:border-surface-800 dark:bg-surface-950"
    >
      <div class="flex min-w-0 flex-1 items-center gap-2">
        <div class="truncate text-xs font-medium">{{ activePaneLabel }}</div>
        <div
          class="shrink-0 text-xs text-surface-500 dark:text-surface-400"
          role="status"
          aria-live="polite"
        >
          {{ paneCount }} / {{ maxPanes }} panes
        </div>
        <span class="sr-only" role="status" aria-live="assertive">{{
          broadcastAnnouncement
        }}</span>
        <Tag
          v-if="broadcast"
          severity="warn"
          class="shrink-0 text-[11px]"
          data-test="terminal-broadcast"
        >
          Broadcasting to {{ paneCount }} panes
        </Tag>
      </div>
      <div class="flex shrink-0 items-center gap-0.5">
        <RecordingControls
          v-if="showRecording && source && recording"
          :connection-id="connectionId"
          :source="source"
          :resource="resource"
          :descriptor="recording"
          :disabled-reason="recordingDisabledReason"
          :stream-status="activeStreamStatus"
          @recording-change="recordingActive = $event"
        />
        <span
          v-if="showRecording"
          class="mx-1 h-4 w-px bg-surface-200 dark:bg-surface-800"
          aria-hidden="true"
        />
        <Button
          v-tooltip.bottom="
            tooltip(`Split right (${keys.splitRight})`, splitBlocked)
          "
          type="button"
          size="small"
          severity="secondary"
          text
          rounded
          class="h-7 w-7 px-0 py-0"
          :disabled="!canSplit"
          aria-label="Split active pane right"
          @click="splitPane(activePaneId, 'horizontal')"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'separator-vertical' }"
            :size="14"
          />
          <span class="sr-only">Split right</span>
        </Button>
        <Button
          v-tooltip.bottom="
            tooltip(`Split down (${keys.splitDown})`, splitBlocked)
          "
          type="button"
          size="small"
          severity="secondary"
          text
          rounded
          class="h-7 w-7 px-0 py-0"
          :disabled="!canSplit"
          aria-label="Split active pane down"
          @click="splitPane(activePaneId, 'vertical')"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'separator-horizontal' }"
            :size="14"
          />
          <span class="sr-only">Split down</span>
        </Button>
        <Button
          v-tooltip.bottom="tooltip('Auto split', splitBlocked)"
          type="button"
          size="small"
          severity="secondary"
          text
          rounded
          class="h-7 w-7 px-0 py-0"
          :disabled="!canSplit"
          aria-label="Auto split active pane"
          @click="splitPane(activePaneId, 'auto')"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'layout-dashboard' }"
            :size="14"
          />
          <span class="sr-only">Auto split</span>
        </Button>
        <Button
          v-tooltip.bottom="tooltip(`Close pane (${keys.closePane})`)"
          type="button"
          size="small"
          severity="secondary"
          text
          rounded
          class="h-7 w-7 px-0 py-0"
          aria-label="Close active pane"
          :disabled="!canClose"
          @click="closePane(activePaneId)"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'x' }" :size="14" />
          <span class="sr-only">Close pane</span>
        </Button>
        <Button
          v-tooltip.bottom="broadcastLabel"
          type="button"
          size="small"
          :severity="broadcast ? 'warn' : 'secondary'"
          text
          rounded
          class="h-7 w-7 px-0 py-0"
          aria-label="Broadcast input to all panes"
          :aria-pressed="broadcast"
          :disabled="singlePane"
          @click="toggleBroadcast"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'radio-tower' }"
            :size="14"
          />
        </Button>
        <Button
          v-tooltip.bottom="tooltip('Reset layout', layoutBlocked)"
          type="button"
          size="small"
          severity="secondary"
          text
          rounded
          class="h-7 w-7 px-0 py-0"
          aria-label="Reset terminal workspace"
          :disabled="recordingBlocksLayout"
          @click="requestReset"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'rotate-ccw' }" :size="14" />
          <span class="sr-only">Reset layout</span>
        </Button>
      </div>
    </div>

    <div class="min-h-0 flex-1 bg-surface-200 p-1 dark:bg-surface-900">
      <TerminalGridNode
        :node="layout"
        :active-pane-id="activePaneId"
        :split-sizes="splitSizes"
        :pane-titles="paneTitles"
        :register-host="registerHost"
        @focus="activePaneId = $event"
        @resize="onResize"
      />
    </div>
    <div class="hidden" aria-hidden="true">
      <template v-for="paneId in panes" :key="paneId">
        <Teleport :to="hosts[paneId] ?? 'body'" :disabled="!hosts[paneId]">
          <TerminalPanel
            :ref="(el) => registerTerminal(paneId, el)"
            :connection-id="connectionId"
            :source="source"
            :resource="resource"
            :record="record"
            :config="terminalConfig"
            :recording="null"
            :recording-enabled="false"
            :stream-key-suffix="paneId"
            :autofocus="paneId === activePaneId"
            pane-commands
            :broadcast-panes="broadcast ? paneCount : 0"
            @pane-command="onPaneCommand"
            @input="(data, pasted) => onPaneInput(paneId, data, pasted)"
            @stream-status-change="onPaneStatusChange(paneId, $event)"
          />
        </Teleport>
      </template>
    </div>
  </div>
</template>
