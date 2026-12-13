<script setup lang="ts">
import { computed, ref, useId } from "vue";
import Button from "primevue/button";
import Popover from "primevue/popover";
import Select from "primevue/select";
import SelectButton from "primevue/selectbutton";
import ToggleSwitch from "primevue/toggleswitch";
import Tooltip from "primevue/tooltip";
import AppIcon from "@/components/AppIcon.vue";
import { terminalShortcutHelp } from "./keymap";
import TerminalShellIntegration from "./TerminalShellIntegration.vue";
import {
  SCROLLBACK_CHOICES,
  scrollbackMemoryHint,
  useTerminalPreferences,
  type CursorStyle,
} from "./preferences";

const props = withDefaults(
  defineProps<{
    mac: boolean;
    buttonClass: string;
    columns?: number;
    snippets?: boolean;
  }>(),
  { columns: 120 },
);
const emit = defineEmits<{ shellIntegration: [] }>();
const vTooltip = Tooltip;
const prefs = useTerminalPreferences();
const current = prefs.preferences;
const popover = ref<InstanceType<typeof Popover> | null>(null);
const copyId = useId();
const readerId = useId();
const cursorLabelId = useId();
const blinkId = useId();
const scrollbackId = useId();
const scrollbackHintId = useId();
const scrollbackHint = computed(() =>
  scrollbackMemoryHint(current.value.scrollback, props.columns),
);

const cursorOptions: { value: CursorStyle; label: string; icon: string }[] = [
  { value: "block", label: "Block cursor", icon: "square" },
  { value: "bar", label: "Bar cursor", icon: "text-cursor" },
  { value: "underline", label: "Underline cursor", icon: "underline" },
];
const scrollbackOptions = SCROLLBACK_CHOICES.map((lines) => ({
  value: lines,
  label: `${lines.toLocaleString()} lines`,
}));

const shortcuts = computed(() =>
  terminalShortcutHelp(props.mac, { snippets: props.snippets }).map(
    ({ label, keys }) => ({ label, keys: keys.join(" ") }),
  ),
);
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
          :model-value="current.copyOnSelect"
          @update:model-value="prefs.toggle('copyOnSelect')"
        />
      </div>
      <div class="flex items-start justify-between gap-3">
        <label :for="readerId" class="text-surface-700 dark:text-surface-200">
          Screen reader mode
          <span class="block text-xs text-muted-color">
            Announces output to assistive tech. Some emoji pickers and input
            methods do not work while it is on.
          </span>
        </label>
        <ToggleSwitch
          class="mt-0.5 shrink-0"
          :input-id="readerId"
          :model-value="current.screenReaderMode"
          @update:model-value="prefs.toggle('screenReaderMode')"
        />
      </div>
      <div class="flex items-center justify-between gap-3">
        <span :id="cursorLabelId" class="text-surface-700 dark:text-surface-200"
          >Cursor</span
        >
        <SelectButton
          :model-value="current.cursorStyle"
          :options="cursorOptions"
          option-label="label"
          option-value="value"
          :allow-empty="false"
          :aria-labelledby="cursorLabelId"
          @update:model-value="prefs.update({ cursorStyle: $event })"
        >
          <template #option="{ option }">
            <AppIcon
              :icon="{ type: 'lucide', value: option.icon }"
              :size="14"
              :title="option.label"
            />
            <span class="sr-only">{{ option.label }}</span>
          </template>
        </SelectButton>
      </div>
      <div class="flex items-center justify-between gap-3">
        <label :for="blinkId" class="text-surface-700 dark:text-surface-200"
          >Blinking cursor</label
        >
        <ToggleSwitch
          class="shrink-0"
          :input-id="blinkId"
          :model-value="current.cursorBlink"
          @update:model-value="prefs.toggle('cursorBlink')"
        />
      </div>
      <div>
        <div class="flex items-center justify-between gap-3">
          <span
            :id="scrollbackId"
            class="text-surface-700 dark:text-surface-200"
            >Scrollback</span
          >
          <!-- Select's combobox is a span, which a <label for> cannot name. -->
          <Select
            :model-value="current.scrollback"
            :options="scrollbackOptions"
            option-label="label"
            option-value="value"
            size="small"
            class="w-36"
            :aria-labelledby="scrollbackId"
            :pt="{ label: { 'aria-describedby': scrollbackHintId } }"
            :pt-options="{ mergeProps: true }"
            @update:model-value="prefs.update({ scrollback: $event })"
          />
        </div>
        <p
          :id="scrollbackHintId"
          class="mt-1 text-xs text-muted-color"
          data-test="scrollback-memory"
        >
          {{ scrollbackHint }}
        </p>
      </div>
      <TerminalShellIntegration
        @set-up="
          popover?.hide();
          emit('shellIntegration');
        "
      />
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
            <dd class="font-mono text-muted-color">
              {{ item.keys }}
            </dd>
          </div>
        </dl>
      </div>
    </div>
  </Popover>
</template>
