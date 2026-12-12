<script setup lang="ts">
import { computed, ref, useId } from "vue";
import Button from "primevue/button";
import Popover from "primevue/popover";
import ToggleSwitch from "primevue/toggleswitch";
import Tooltip from "primevue/tooltip";
import AppIcon from "@/components/AppIcon.vue";
import { shortcutLabel, TerminalCommand } from "./keymap";

const props = defineProps<{
  mac: boolean;
  copyOnSelect: boolean;
  screenReaderMode: boolean;
  buttonClass: string;
}>();
const emit = defineEmits<{
  toggle: [key: "copyOnSelect" | "screenReaderMode"];
}>();
const vTooltip = Tooltip;
const popover = ref<InstanceType<typeof Popover> | null>(null);
const copyId = useId();
const readerId = useId();

const shortcuts = computed(() => [
  { label: "Find", keys: shortcutLabel(TerminalCommand.Find, props.mac) },
  {
    label: "Copy selection",
    keys: props.mac ? "⌘C" : shortcutLabel(TerminalCommand.Copy, props.mac),
  },
  {
    label: "Paste",
    keys: props.mac ? "⌘V" : shortcutLabel(TerminalCommand.Paste, props.mac),
  },
  { label: "Clear", keys: shortcutLabel(TerminalCommand.Clear, props.mac) },
  {
    label: "Zoom in / out / reset",
    keys: [
      TerminalCommand.ZoomIn,
      TerminalCommand.ZoomOut,
      TerminalCommand.ZoomReset,
    ]
      .map((c) => shortcutLabel(c, props.mac))
      .join("  "),
  },
]);
</script>

<template>
  <Button
    v-tooltip.bottom="'Terminal settings'"
    type="button"
    text
    severity="secondary"
    aria-label="Terminal settings"
    aria-haspopup="dialog"
    :pt="{ root: buttonClass }"
    @click="popover?.toggle($event)"
  >
    <AppIcon :icon="{ type: 'lucide', value: 'settings-2' }" :size="15" />
  </Button>
  <Popover ref="popover">
    <div class="w-72 space-y-3 text-sm" aria-label="Terminal settings">
      <div class="flex items-center justify-between gap-3">
        <label :for="copyId" class="text-surface-700 dark:text-surface-200"
          >Copy on select</label
        >
        <ToggleSwitch
          class="shrink-0"
          :input-id="copyId"
          :model-value="copyOnSelect"
          @update:model-value="emit('toggle', 'copyOnSelect')"
        />
      </div>
      <div class="flex items-start justify-between gap-3">
        <label :for="readerId" class="text-surface-700 dark:text-surface-200">
          Screen reader mode
          <span class="block text-xs text-surface-500 dark:text-surface-400">
            Announces output to assistive tech. Some emoji pickers and input
            methods do not work while it is on.
          </span>
        </label>
        <ToggleSwitch
          class="mt-0.5 shrink-0"
          :input-id="readerId"
          :model-value="screenReaderMode"
          @update:model-value="emit('toggle', 'screenReaderMode')"
        />
      </div>
      <div
        class="border-t border-surface-200 pt-3 dark:border-surface-700"
        aria-label="Keyboard shortcuts"
      >
        <p
          class="mb-1.5 text-xs font-semibold text-surface-500 uppercase dark:text-surface-400"
        >
          Shortcuts
        </p>
        <dl class="space-y-1 text-xs">
          <div
            v-for="item in shortcuts"
            :key="item.label"
            class="flex justify-between gap-3"
          >
            <dt class="text-surface-600 dark:text-surface-300">
              {{ item.label }}
            </dt>
            <dd class="font-mono text-surface-500 dark:text-surface-400">
              {{ item.keys }}
            </dd>
          </div>
        </dl>
      </div>
    </div>
  </Popover>
</template>
