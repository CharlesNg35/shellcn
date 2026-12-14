<script setup lang="ts">
import { ref } from "vue";
import Button from "primevue/button";
import Tag from "primevue/tag";
import Tooltip from "primevue/tooltip";
import AppIcon from "@/components/AppIcon.vue";
import { useRovingFocus } from "@/composables/useRovingFocus";
import { shortcutLabel, TerminalCommand } from "./keymap";
import type { ConnectionState } from "./connectionState";

const props = defineProps<{
  state: ConnectionState;
  reason?: string | null;
  title: string;
  active?: boolean;
  paneCount?: number;
  maximized?: boolean;
  searchEnabled: boolean;
  searchOpen: boolean;
  mac: boolean;
  canPaste: boolean;
  broadcasting?: boolean;
  // The pane's connection card is showing its state and Reconnect, so the
  // header keeps only the dot and gives the title the room.
  noticeShown?: boolean;
}>();
const emit = defineEmits<{
  command: [command: TerminalCommand];
  reconnect: [];
}>();
const vTooltip = Tooltip;
const root = ref<HTMLElement | null>(null);
const roving = useRovingFocus(root, "button", {
  orientation: "horizontal",
});

// Focus moved by a shortcut comes from script, which browsers do not treat as
// :focus-visible, so the ring is forced until the control loses focus.
const KEYBOARD_FOCUS = ["ring-2", "ring-primary-500", "ring-inset"];

function focus(): void {
  roving.apply();
  const el = root.value?.querySelector<HTMLElement>("[tabindex='0']");
  if (!el) return;
  el.classList.add(...KEYBOARD_FOCUS);
  el.addEventListener("blur", () => el.classList.remove(...KEYBOARD_FOCUS), {
    once: true,
  });
  el.focus();
}
defineExpose({ focus });

const iconButton =
  "flex h-6 w-6 shrink-0 items-center justify-center rounded p-0 text-surface-600 transition-colors hover:bg-surface-100 hover:text-surface-900 dark:text-surface-300 dark:hover:bg-surface-800 dark:hover:text-surface-0";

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
    :aria-label="`${title} controls`"
    :draggable="(paneCount ?? 1) > 1"
    :data-pane-drag-handle="(paneCount ?? 1) > 1 ? '' : undefined"
    class="@container flex h-8 shrink-0 items-center gap-1 border-b px-2 transition-colors motion-reduce:transition-none"
    :style="(paneCount ?? 1) > 1 ? { cursor: 'grab' } : undefined"
    :class="
      active
        ? 'border-primary-500/60 bg-primary-50/60 dark:border-primary-400/50 dark:bg-primary-950/30'
        : 'border-surface-200 bg-surface-50 dark:border-surface-800 dark:bg-surface-900'
    "
    @keydown="roving.onKeydown"
    @focusin="roving.onFocusin"
  >
    <div
      class="flex min-w-0 flex-1 items-center gap-1.5 text-xs"
      :title="reason ?? undefined"
    >
      <span
        v-tooltip.bottom="reason ? `${state.label}: ${reason}` : state.label"
        role="img"
        :aria-label="state.label"
        class="h-2 w-2 shrink-0 rounded-full"
        :class="toneClass[state.tone]"
        data-test="terminal-status-dot"
      />
      <span
        class="min-w-0 truncate font-medium"
        :class="
          active
            ? 'text-surface-900 dark:text-surface-0'
            : 'text-surface-600 dark:text-surface-300'
        "
        data-test="terminal-title"
        >{{ title }}</span
      >
      <span
        class="shrink-0 truncate text-muted-color"
        :class="{ 'sr-only': state.tone === 'ok' || noticeShown }"
        aria-hidden="true"
        data-test="terminal-status"
        >{{ state.label }}</span
      >
      <span class="sr-only" role="status" aria-live="polite">{{
        state.announcement
      }}</span>
      <Tag
        v-if="broadcasting"
        severity="warn"
        class="shrink-0 px-1.5 py-0 text-[11px]"
        data-test="terminal-broadcasting"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: 'radio-tower' }"
          :size="12"
          aria-hidden="true"
        />
        <span class="hidden @[22rem]:inline">Broadcast</span>
      </Tag>
    </div>
    <Button
      v-if="state.tone !== 'ok' && !noticeShown"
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

    <div class="flex shrink-0 items-center justify-end gap-0.5">
      <slot name="controls" />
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
        <AppIcon :icon="{ type: 'lucide', value: 'search' }" :size="14" />
      </Button>
      <!-- Narrow panes keep find, maximize and close; the rest stays reachable
           from the context menu and the keyboard. -->
      <div class="hidden items-center gap-0.5 @[30rem]:flex">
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
          <AppIcon :icon="{ type: 'lucide', value: 'copy' }" :size="14" />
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
            :size="14"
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
          <AppIcon :icon="{ type: 'lucide', value: 'eraser' }" :size="14" />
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
          <AppIcon :icon="{ type: 'lucide', value: 'file-down' }" :size="14" />
        </Button>
      </div>
      <template v-if="(paneCount ?? 1) > 1">
        <Button
          v-tooltip.bottom="
            tip(
              maximized ? 'Restore pane' : 'Maximize pane',
              TerminalCommand.Maximize,
            )
          "
          type="button"
          text
          severity="secondary"
          :aria-label="maximized ? 'Restore pane' : 'Maximize pane'"
          :aria-pressed="maximized"
          :pt="{ root: iconButton }"
          @click="emit('command', TerminalCommand.Maximize)"
        >
          <AppIcon
            :icon="{
              type: 'lucide',
              value: maximized ? 'minimize-2' : 'maximize-2',
            }"
            :size="14"
          />
        </Button>
        <Button
          v-tooltip.bottom="tip('Close pane', TerminalCommand.ClosePane)"
          type="button"
          text
          severity="secondary"
          aria-label="Close pane"
          :pt="{ root: iconButton }"
          @click="emit('command', TerminalCommand.ClosePane)"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'x' }" :size="14" />
        </Button>
      </template>
    </div>
  </div>
</template>
