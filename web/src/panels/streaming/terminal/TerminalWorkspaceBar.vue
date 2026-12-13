<script setup lang="ts">
import Button from "primevue/button";
import Tab from "primevue/tab";
import TabList from "primevue/tablist";
import Tooltip from "primevue/tooltip";
import AppIcon from "@/components/AppIcon.vue";
import TerminalSettings from "./TerminalSettings.vue";
import { shortcutLabel, TerminalCommand } from "./keymap";
import type { WorkspaceTabView } from "./workspace";

const props = defineProps<{
  tabs: WorkspaceTabView[];
  activeTabId: string;
  mac: boolean;
  canAddTab: boolean;
  canSplit: boolean;
  splitBlockedReason?: string | null;
  panes: number;
  // Panes of the active tab hidden behind a maximized one.
  hiddenPanes: number;
  broadcast: boolean;
  snippets: boolean;
  zoom: boolean;
  fontSize: number;
  columns?: number;
}>();
const emit = defineEmits<{
  close: [tabId: string];
  command: [command: TerminalCommand];
  reset: [];
  shellIntegration: [];
}>();
const vTooltip = Tooltip;

const iconButton =
  "flex h-7 w-7 shrink-0 items-center justify-center rounded p-0 text-surface-600 transition-colors hover:bg-surface-100 hover:text-surface-900 disabled:pointer-events-none disabled:opacity-40 dark:text-surface-300 dark:hover:bg-surface-800 dark:hover:text-surface-0";

// Kept focusable and hoverable (aria-disabled, not disabled) so the tooltip can
// say why splitting is blocked.
const blockedButton = `${iconButton} cursor-not-allowed opacity-40 hover:bg-transparent hover:text-surface-600 dark:hover:bg-transparent dark:hover:text-surface-300`;

const toneClass = {
  ok: "bg-emerald-500",
  pending: "bg-amber-400 motion-safe:animate-pulse",
  down: "bg-rose-500",
} as const;

function tip(
  label: string,
  command?: TerminalCommand,
  blocked?: string | null,
) {
  return {
    value:
      blocked ??
      (command ? `${label} (${shortcutLabel(command, props.mac)})` : label),
    showDelay: 300,
  };
}

function onTabKey(event: KeyboardEvent, tabId: string): void {
  if (event.key === "Delete") {
    event.preventDefault();
    emit("close", tabId);
  }
}
</script>

<template>
  <div
    class="flex h-9 shrink-0 items-center gap-1 border-b border-surface-200 bg-surface-50 pr-1.5 dark:border-surface-800 dark:bg-surface-900"
  >
    <TabList
      :pt="{
        root: 'flex min-w-0 flex-1',
        content: 'min-w-0 overflow-x-auto [scrollbar-width:none]',
        tabList: {
          class: 'flex h-9 items-stretch',
          'aria-label': 'Terminal tabs',
        },
        activeBar: 'hidden',
      }"
    >
      <Tab
        v-for="tab in tabs"
        :key="tab.id"
        :value="tab.id"
        as="div"
        :pt="{
          root: {
            class: [
              'group relative flex max-w-56 min-w-0 cursor-pointer items-center gap-1.5 border-r border-surface-200 pr-1 pl-3 text-xs outline-none select-none focus-visible:ring-2 focus-visible:ring-primary-500 focus-visible:ring-inset dark:border-surface-800',
              tab.id === activeTabId
                ? 'bg-surface-0 font-medium text-surface-900 shadow-[inset_0_2px_0_var(--p-primary-500)] dark:bg-surface-950 dark:text-surface-0'
                : 'text-surface-600 hover:bg-surface-100 dark:text-surface-300 dark:hover:bg-surface-800',
            ],
          },
        }"
        :data-test="`terminal-tab`"
        @keydown="onTabKey($event, tab.id)"
        @auxclick.prevent="$event.button === 1 && emit('close', tab.id)"
      >
        <span
          class="h-1.5 w-1.5 shrink-0 rounded-full"
          :class="toneClass[tab.tone]"
          aria-hidden="true"
        />
        <AppIcon
          :icon="{ type: 'lucide', value: 'square-terminal' }"
          :size="13"
          class="shrink-0"
        />
        <span class="truncate">{{ tab.title }}</span>
        <span
          v-if="tab.panes > 1"
          class="shrink-0 rounded bg-surface-200 px-1 text-[10px] text-surface-600 tabular-nums dark:bg-surface-700 dark:text-surface-200"
          :aria-label="`${tab.panes} panes`"
          >{{ tab.panes }}</span
        >
        <Button
          v-if="tabs.length > 1"
          type="button"
          text
          severity="secondary"
          :aria-label="`Close ${tab.title}`"
          tabindex="-1"
          :pt="{
            root: 'ml-0.5 flex h-5 w-5 shrink-0 items-center justify-center rounded p-0 text-surface-500 opacity-0 transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100 hover:bg-surface-200 hover:text-surface-900 dark:hover:bg-surface-700 dark:hover:text-surface-0',
          }"
          :class="{ 'opacity-100': tab.id === activeTabId }"
          @click.stop="emit('close', tab.id)"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'x' }" :size="12" />
        </Button>
      </Tab>
    </TabList>
    <Button
      v-tooltip.bottom="
        tip(
          'New terminal tab',
          TerminalCommand.NewTab,
          canAddTab
            ? null
            : (splitBlockedReason ?? 'Terminal session limit reached'),
        )
      "
      type="button"
      text
      severity="secondary"
      aria-label="New terminal tab"
      :aria-disabled="!canAddTab"
      :pt="{ root: canAddTab ? iconButton : blockedButton }"
      @click="canAddTab && emit('command', TerminalCommand.NewTab)"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'plus' }" :size="15" />
    </Button>

    <div class="ml-auto flex shrink-0 items-center gap-0.5">
      <Button
        v-if="hiddenPanes > 0"
        v-tooltip.bottom="
          tip('Restore the split view', TerminalCommand.Maximize)
        "
        type="button"
        size="small"
        variant="outlined"
        severity="secondary"
        class="mr-1 h-6 shrink-0 gap-1 px-2 text-xs"
        data-test="terminal-hidden-panes"
        @click="emit('command', TerminalCommand.Maximize)"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: 'minimize-2' }"
          :size="12"
          aria-hidden="true"
        />
        +{{ hiddenPanes }} hidden {{ hiddenPanes === 1 ? "pane" : "panes" }}
      </Button>
      <slot name="recording" />
      <Button
        v-tooltip.bottom="
          tip(
            'Split right',
            TerminalCommand.SplitRight,
            canSplit ? null : splitBlockedReason,
          )
        "
        type="button"
        text
        severity="secondary"
        aria-label="Split active pane right"
        :aria-disabled="!canSplit"
        :pt="{ root: canSplit ? iconButton : blockedButton }"
        @click="canSplit && emit('command', TerminalCommand.SplitRight)"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'columns-2' }" :size="15" />
      </Button>
      <Button
        v-tooltip.bottom="
          tip(
            'Split down',
            TerminalCommand.SplitDown,
            canSplit ? null : splitBlockedReason,
          )
        "
        type="button"
        text
        severity="secondary"
        aria-label="Split active pane down"
        :aria-disabled="!canSplit"
        :pt="{ root: canSplit ? iconButton : blockedButton }"
        @click="canSplit && emit('command', TerminalCommand.SplitDown)"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'rows-2' }" :size="15" />
      </Button>
      <Button
        v-tooltip.bottom="
          tip(
            'Broadcast input to all panes of this tab',
            TerminalCommand.Broadcast,
          )
        "
        type="button"
        :text="!broadcast"
        :severity="broadcast ? 'warn' : 'secondary'"
        aria-label="Broadcast input to all panes"
        :aria-pressed="broadcast"
        :disabled="panes < 2"
        :pt="{
          root: broadcast
            ? `${iconButton} bg-amber-100 text-amber-800 hover:bg-amber-200 dark:bg-amber-900/50 dark:text-amber-200 dark:hover:bg-amber-900`
            : iconButton,
        }"
        @click="emit('command', TerminalCommand.Broadcast)"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'radio-tower' }" :size="15" />
      </Button>
      <Button
        v-if="snippets"
        v-tooltip.bottom="tip('Snippets', TerminalCommand.Snippets)"
        type="button"
        text
        severity="secondary"
        aria-label="Insert a snippet"
        aria-haspopup="dialog"
        :pt="{ root: iconButton }"
        @click="emit('command', TerminalCommand.Snippets)"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'square-code' }" :size="15" />
      </Button>
      <template v-if="zoom">
        <span
          class="mx-1 h-4 w-px bg-surface-200 dark:bg-surface-700"
          aria-hidden="true"
        />
        <Button
          v-tooltip.bottom="tip('Smaller text', TerminalCommand.ZoomOut)"
          type="button"
          text
          severity="secondary"
          aria-label="Zoom out"
          :pt="{ root: iconButton }"
          @click="emit('command', TerminalCommand.ZoomOut)"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'minus' }" :size="14" />
        </Button>
        <Button
          v-tooltip.bottom="tip('Reset text size', TerminalCommand.ZoomReset)"
          type="button"
          text
          severity="secondary"
          :aria-label="`Reset zoom from ${fontSize}px`"
          :label="`${fontSize}px`"
          :pt="{
            root: 'flex h-7 min-w-10 items-center justify-center rounded px-1 transition-colors hover:bg-surface-100 dark:hover:bg-surface-800',
            label:
              'text-[11px] tabular-nums text-surface-600 dark:text-surface-300',
          }"
          @click="emit('command', TerminalCommand.ZoomReset)"
        />
        <Button
          v-tooltip.bottom="tip('Larger text', TerminalCommand.ZoomIn)"
          type="button"
          text
          severity="secondary"
          aria-label="Zoom in"
          :pt="{ root: iconButton }"
          @click="emit('command', TerminalCommand.ZoomIn)"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'plus' }" :size="14" />
        </Button>
      </template>
      <span
        class="mx-1 h-4 w-px bg-surface-200 dark:bg-surface-700"
        aria-hidden="true"
      />
      <Button
        v-tooltip.bottom="tip('Reset workspace')"
        type="button"
        text
        severity="secondary"
        aria-label="Reset terminal workspace"
        :pt="{ root: iconButton }"
        @click="emit('reset')"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'rotate-ccw' }" :size="14" />
      </Button>
      <TerminalSettings
        :mac="mac"
        :button-class="iconButton"
        :columns="columns"
        :snippets="snippets"
        @shell-integration="emit('shellIntegration')"
      />
    </div>
  </div>
</template>
