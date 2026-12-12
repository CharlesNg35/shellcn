<script setup lang="ts">
import { ref } from "vue";
import Button from "primevue/button";
import Tooltip from "primevue/tooltip";
import AppIcon from "@/components/AppIcon.vue";
import TerminalSettings from "./TerminalSettings.vue";
import { shortcutLabel, TerminalCommand } from "./keymap";
import type { ConnectionState } from "./connectionState";

const props = defineProps<{
  state: ConnectionState;
  reason?: string | null;
  fontSize: number;
  zoomEnabled: boolean;
  searchEnabled: boolean;
  searchOpen: boolean;
  mac: boolean;
  canPaste: boolean;
  columns?: number;
  paneCommands?: boolean;
  broadcasting?: boolean;
}>();
const emit = defineEmits<{
  command: [command: TerminalCommand];
  reconnect: [];
}>();
const vTooltip = Tooltip;
const root = ref<HTMLElement | null>(null);

function focus(): void {
  root.value
    ?.querySelector<HTMLElement>("button:not([disabled]), [tabindex='0']")
    ?.focus();
}
defineExpose({ focus });

const iconButton =
  "flex h-7 w-7 shrink-0 items-center justify-center rounded p-0 text-surface-600 transition-colors hover:bg-surface-100 hover:text-surface-900 dark:text-surface-300 dark:hover:bg-surface-800 dark:hover:text-surface-0";

const toneClass: Record<ConnectionState["tone"], string> = {
  ok: "bg-emerald-500",
  pending: "bg-amber-400 motion-safe:animate-pulse",
  down: "bg-rose-500",
};

function tip(label: string, command?: TerminalCommand) {
  return {
    value: command ? `${label} (${shortcutLabel(command, props.mac)})` : label,
    showDelay: 300,
  };
}
</script>

<template>
  <div
    ref="root"
    role="toolbar"
    aria-label="Terminal"
    class="@container flex min-h-9 shrink-0 items-center gap-1 border-b border-surface-200 bg-surface-0 px-2 dark:border-surface-800 dark:bg-surface-950"
  >
    <div
      class="flex min-w-0 items-center gap-1.5 pr-1 text-xs text-surface-600 dark:text-surface-300"
      :title="reason ?? undefined"
    >
      <span
        class="h-2 w-2 shrink-0 rounded-full"
        :class="toneClass[state.tone]"
        aria-hidden="true"
      />
      <span class="truncate" aria-hidden="true" data-test="terminal-status">{{
        state.label
      }}</span>
      <span class="sr-only" role="status" aria-live="polite">{{
        state.announcement
      }}</span>
      <span
        v-if="broadcasting"
        class="flex shrink-0 items-center gap-1 rounded bg-amber-100 px-1.5 py-0.5 text-[11px] font-medium text-amber-800 dark:bg-amber-900/40 dark:text-amber-200"
        data-test="terminal-broadcasting"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: 'radio-tower' }"
          :size="12"
          aria-hidden="true"
        />
        Broadcast
      </span>
    </div>
    <Button
      v-if="state.tone !== 'ok'"
      v-tooltip.bottom="tip('Reconnect')"
      type="button"
      text
      severity="secondary"
      aria-label="Reconnect"
      :pt="{ root: iconButton }"
      @click="emit('reconnect')"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'refresh-cw' }" :size="14" />
    </Button>

    <div class="flex min-w-0 flex-1 items-center justify-end gap-0.5">
      <slot name="controls" />
      <slot name="recording" />
      <Button
        v-if="searchEnabled"
        v-tooltip.bottom="tip('Find', TerminalCommand.Find)"
        type="button"
        text
        severity="secondary"
        aria-label="Search terminal"
        :aria-pressed="searchOpen"
        :pt="{ root: iconButton }"
        @click="emit('command', TerminalCommand.Find)"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'search' }" :size="15" />
      </Button>
      <!-- Narrow grid panes keep find and settings; the rest stays reachable from
           the context menu and the keyboard. -->
      <div class="hidden items-center gap-0.5 @[26rem]:flex">
        <Button
          v-tooltip.bottom="
            tip('Copy selection', mac ? undefined : TerminalCommand.Copy)
          "
          type="button"
          text
          severity="secondary"
          aria-label="Copy selection"
          :pt="{ root: iconButton }"
          @click="emit('command', TerminalCommand.Copy)"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'copy' }" :size="15" />
        </Button>
        <Button
          v-if="canPaste"
          v-tooltip.bottom="
            tip('Paste', mac ? undefined : TerminalCommand.Paste)
          "
          type="button"
          text
          severity="secondary"
          aria-label="Paste"
          :pt="{ root: iconButton }"
          @click="emit('command', TerminalCommand.Paste)"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'clipboard-paste' }"
            :size="15"
          />
        </Button>
        <Button
          v-tooltip.bottom="tip('Clear', TerminalCommand.Clear)"
          type="button"
          text
          severity="secondary"
          aria-label="Clear terminal"
          :pt="{ root: iconButton }"
          @click="emit('command', TerminalCommand.Clear)"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'eraser' }" :size="15" />
        </Button>
        <Button
          v-tooltip.bottom="tip('Save output', TerminalCommand.SaveOutput)"
          type="button"
          text
          severity="secondary"
          aria-label="Save output"
          :pt="{ root: iconButton }"
          @click="emit('command', TerminalCommand.SaveOutput)"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'file-down' }" :size="15" />
        </Button>
      </div>
      <div v-if="zoomEnabled" class="hidden items-center gap-0.5 @[34rem]:flex">
        <span
          class="mx-1 h-4 w-px bg-surface-200 dark:bg-surface-800"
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
          aria-label="Reset zoom"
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
      </div>
      <TerminalSettings
        :mac="mac"
        :button-class="iconButton"
        :columns="columns"
        :pane-commands="paneCommands"
      />
    </div>
  </div>
</template>
