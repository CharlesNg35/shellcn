<script setup lang="ts">
import { computed, ref } from "vue";
import Button from "primevue/button";
import Menu from "primevue/menu";
import Popover from "primevue/popover";
import Select from "primevue/select";
import SelectButton from "primevue/selectbutton";
import Toolbar from "primevue/toolbar";
import AppIcon from "@/components/AppIcon.vue";
import DesktopClipboardPanel from "./DesktopClipboardPanel.vue";
import { KEY_COMBOS, type KeyCombo } from "./keys";
import { formatRate, type ConnectionRate } from "./useConnectionRate";
import { ESCAPE_CHORD_LABEL } from "./useEscapeChord";
import type { QualityPreset, ScaleMode } from "./types";

const props = defineProps<{
  ready: boolean;
  canResize: boolean;
  syncsClipboard: boolean;
  rate: ConnectionRate | null;
  remoteText: string;
  clipboardError: string | null;
  fullscreen: boolean;
}>();
const emit = defineEmits<{
  combo: [combo: KeyCombo];
  toggleFullscreen: [];
  sendClipboard: [text: string];
  typeText: [text: string];
  readLocal: [];
}>();

const scaleMode = defineModel<ScaleMode>("scaleMode", { required: true });
const quality = defineModel<QualityPreset>("quality", { required: true });
const viewOnly = defineModel<boolean>("viewOnly", { required: true });
const clipboardText = defineModel<string>("clipboardText", { default: "" });

const keysMenu = ref<InstanceType<typeof Menu> | null>(null);
const clipboardPopover = ref<InstanceType<typeof Popover> | null>(null);
const helpPopover = ref<InstanceType<typeof Popover> | null>(null);

const keyItems = computed(() =>
  KEY_COMBOS.map((combo) => ({
    label: combo.label,
    command: () => emit("combo", combo),
  })),
);

const scaleOptions = computed(() =>
  [
    { value: "fit", label: "Fit to panel", icon: "scaling" },
    { value: "actual", label: "Actual size", icon: "scan" },
    { value: "remote", label: "Resize remote desktop", icon: "monitor-cog" },
  ].filter((o) => o.value !== "remote" || props.canResize),
);

const qualityOptions = [
  { value: "high", label: "High quality" },
  { value: "balanced", label: "Balanced" },
  { value: "low", label: "Low bandwidth" },
];

const readout = computed(() => {
  if (!props.ready || !props.rate) return "";
  const size =
    props.rate.width && props.rate.height
      ? `${props.rate.width}×${props.rate.height}`
      : "";
  return [size, formatRate(props.rate.bytesPerSecond)]
    .filter(Boolean)
    .join(" · ");
});

defineExpose({ focusFirst });
const root = ref<HTMLElement | null>(null);
function focusFirst(): void {
  root.value?.querySelector<HTMLElement>("button:not([disabled])")?.focus();
}
</script>

<template>
  <div ref="root">
    <Toolbar
      :pt="{
        root: 'flex flex-wrap items-center justify-between gap-2 border-b border-white/5 bg-surface-950 px-2 py-1 text-xs text-surface-300',
        start: 'flex min-w-0 items-center gap-2',
        end: 'flex flex-wrap items-center justify-end gap-1',
      }"
      :pt-options="{ mergeProps: false, mergeSections: true }"
      aria-label="Remote desktop controls"
    >
      <template #start>
        <span
          v-if="readout"
          class="font-mono text-[11px] text-surface-400 tabular-nums"
          data-testid="desktop-readout"
          >{{ readout }}</span
        >
        <span
          v-if="viewOnly && ready"
          class="rounded-full bg-amber-500/15 px-2 py-0.5 font-medium text-amber-300"
          role="status"
          >View only</span
        >
      </template>
      <template #end>
        <Button
          size="small"
          variant="text"
          severity="secondary"
          :disabled="!ready || viewOnly"
          aria-haspopup="menu"
          aria-label="Send special keys"
          @click="keysMenu?.toggle($event)"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'keyboard' }" :size="15" />
          <span class="hidden sm:inline">Keys</span>
        </Button>
        <Menu ref="keysMenu" :model="keyItems" popup />

        <Button
          size="small"
          variant="text"
          severity="secondary"
          :disabled="!ready"
          aria-haspopup="dialog"
          aria-label="Clipboard and paste"
          @click="clipboardPopover?.toggle($event)"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'clipboard-paste' }"
            :size="15"
          />
          <span class="hidden sm:inline">Clipboard</span>
        </Button>
        <Popover ref="clipboardPopover">
          <DesktopClipboardPanel
            v-model="clipboardText"
            :syncs-clipboard="syncsClipboard"
            :remote-text="remoteText"
            :error="clipboardError"
            :disabled="!ready || viewOnly"
            @send="emit('sendClipboard', $event)"
            @type="emit('typeText', $event)"
            @read-local="emit('readLocal')"
          />
        </Popover>

        <Button
          size="small"
          variant="text"
          :severity="viewOnly ? 'warn' : 'secondary'"
          :aria-pressed="viewOnly"
          :disabled="!ready"
          aria-label="View only"
          @click="viewOnly = !viewOnly"
        >
          <AppIcon
            :icon="{
              type: 'lucide',
              value: viewOnly ? 'eye' : 'mouse-pointer',
            }"
            :size="15"
          />
        </Button>

        <SelectButton
          v-model="scaleMode"
          :options="scaleOptions"
          option-label="label"
          option-value="value"
          :allow-empty="false"
          aria-label="Scaling"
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

        <Select
          v-model="quality"
          :options="qualityOptions"
          option-label="label"
          option-value="value"
          size="small"
          aria-label="Picture quality"
          class="w-36"
        />

        <slot />

        <Button
          size="small"
          variant="text"
          severity="secondary"
          :aria-label="fullscreen ? 'Exit full screen' : 'Full screen'"
          @click="emit('toggleFullscreen')"
        >
          <AppIcon
            :icon="{
              type: 'lucide',
              value: fullscreen ? 'minimize' : 'maximize',
            }"
            :size="15"
          />
        </Button>
        <Button
          size="small"
          variant="text"
          severity="secondary"
          aria-label="Keyboard help"
          aria-haspopup="dialog"
          @click="helpPopover?.toggle($event)"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'circle-help' }"
            :size="15"
          />
        </Button>
        <Popover ref="helpPopover">
          <div class="w-72 space-y-2 text-sm">
            <p class="font-medium">Keyboard</p>
            <p>
              While the desktop has focus every key goes to the remote machine,
              including Tab and Esc. Press
              <kbd class="rounded border px-1 font-mono text-xs">{{
                ESCAPE_CHORD_LABEL
              }}</kbd>
              together to give focus back to this page.
            </p>
            <p>
              Use <strong>Keys</strong> for shortcuts your computer would catch
              itself, such as Ctrl+Alt+Del. In full screen, supported browsers
              pass Esc and the Windows key to the remote machine; hold Esc to
              leave full screen.
            </p>
          </div>
        </Popover>
      </template>
    </Toolbar>
  </div>
</template>
