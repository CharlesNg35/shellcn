<script setup lang="ts">
import { computed, ref, useId } from "vue";
import Button from "primevue/button";
import Menu from "primevue/menu";
import Popover from "primevue/popover";
import Select from "primevue/select";
import SelectButton from "primevue/selectbutton";
import Toolbar from "primevue/toolbar";
import AppIcon from "@/components/AppIcon.vue";
import { segmentTextOption } from "@/primevue/preset";
import DesktopClipboardPanel from "./DesktopClipboardPanel.vue";
import { KEY_COMBOS, type KeyCombo } from "./keys";
import { formatRate, type ConnectionRate } from "./useConnectionRate";
import { ESCAPE_CHORD_LABEL } from "./useEscapeChord";
import type { Tone } from "./desktopState";
import type { QualityPreset, ScaleMode } from "./types";

const props = defineProps<{
  ready: boolean;
  canResize: boolean;
  syncsClipboard: boolean;
  rate: ConnectionRate | null;
  remoteText: string;
  remoteTooLarge?: boolean;
  clipboardError: string | null;
  fullscreen: boolean;
  viewOnlyLocked?: boolean;
  status: { label: string; tone: Tone };
}>();
const emit = defineEmits<{
  combo: [combo: KeyCombo];
  toggleFullscreen: [];
  sendClipboard: [text: string];
  typeText: [text: string];
  readLocal: [];
  engaged: [open: boolean];
}>();

const scaleMode = defineModel<ScaleMode>("scaleMode", { required: true });
const quality = defineModel<QualityPreset>("quality", { required: true });
const viewOnly = defineModel<boolean>("viewOnly", { required: true });
const clipboardText = defineModel<string>("clipboardText", { default: "" });
const autoSyncClipboard = defineModel<boolean>("autoSyncClipboard", {
  default: false,
});
const pinned = defineModel<boolean>("pinned", { default: false });

// Open menus and popovers keep an auto-hiding toolbar on screen.
let openOverlays = 0;
function overlay(open: boolean): void {
  openOverlays = Math.max(0, openOverlays + (open ? 1 : -1));
  emit("engaged", openOverlays > 0);
}

const dotTone: Record<Tone, string> = {
  ok: "bg-emerald-500",
  pending: "bg-amber-400 motion-safe:animate-pulse",
  info: "bg-surface-400",
  down: "bg-rose-400",
};

const keysMenu = ref<InstanceType<typeof Menu> | null>(null);
const clipboardPopover = ref<InstanceType<typeof Popover> | null>(null);
const helpPopover = ref<InstanceType<typeof Popover> | null>(null);
const displayPopover = ref<InstanceType<typeof Popover> | null>(null);

const scaleLabelId = useId();
const qualityId = useId();

const keyItems = computed(() =>
  KEY_COMBOS.map((combo) => ({
    label: combo.label,
    command: () => emit("combo", combo),
  })),
);

const scaleOptions = computed(() =>
  [
    { value: "fit", label: "Fit", title: "Fit to panel" },
    { value: "actual", label: "Actual", title: "Actual size" },
    { value: "remote", label: "Match", title: "Match panel size" },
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
  // The rate is shown only while the desktop is sending: an idle desktop
  // says nothing rather than a permanent "0 B/s".
  const rate = props.rate.bytesPerSecond;
  return [size, rate ? formatRate(rate) : ""].filter(Boolean).join(" · ");
});

defineExpose({ focusFirst });
const root = ref<HTMLElement | null>(null);
function focusFirst(): void {
  root.value?.querySelector<HTMLElement>("button:not([disabled])")?.focus();
}
</script>

<template>
  <!-- The bar is dark in both themes, so its controls use their dark styles;
       popovers teleport out and keep following the app theme. -->
  <div ref="root" class="dark">
    <Toolbar
      :pt="{
        root: 'flex min-h-9 flex-nowrap items-center justify-between gap-2 border-b border-white/5 bg-surface-950 px-2 py-0.5 text-xs text-surface-300',
        start: 'flex min-w-0 shrink items-center gap-2 overflow-hidden',
        end: 'flex shrink-0 items-center justify-end gap-0.5',
      }"
      :pt-options="{ mergeProps: false, mergeSections: true }"
      aria-label="Remote desktop controls"
    >
      <template #start>
        <span
          class="inline-flex shrink-0 items-center gap-1.5 text-surface-300"
          role="status"
          aria-live="polite"
          data-testid="desktop-status"
        >
          <span
            class="h-2 w-2 rounded-full"
            :class="dotTone[status.tone]"
            aria-hidden="true"
          />
          {{ status.label }}
        </span>
        <span
          v-if="readout"
          class="truncate font-mono text-[11px] text-muted-color tabular-nums"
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
        <Menu
          ref="keysMenu"
          :model="keyItems"
          popup
          @show="overlay(true)"
          @hide="overlay(false)"
        />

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
        <Popover
          ref="clipboardPopover"
          @show="overlay(true)"
          @hide="overlay(false)"
        >
          <DesktopClipboardPanel
            v-model="clipboardText"
            v-model:auto-sync="autoSyncClipboard"
            :syncs-clipboard="syncsClipboard"
            :remote-text="remoteText"
            :remote-too-large="remoteTooLarge"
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
          :disabled="!ready || viewOnlyLocked"
          :aria-label="
            viewOnlyLocked ? 'View only, set by the connection' : 'View only'
          "
          :title="
            viewOnlyLocked
              ? 'This connection is view only: the gateway drops all input.'
              : undefined
          "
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

        <Button
          size="small"
          variant="text"
          severity="secondary"
          aria-haspopup="dialog"
          aria-label="Display settings"
          @click="displayPopover?.toggle($event)"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'monitor-cog' }"
            :size="15"
          />
          <span class="hidden md:inline">Display</span>
        </Button>
        <Popover
          ref="displayPopover"
          @show="overlay(true)"
          @hide="overlay(false)"
        >
          <div class="flex w-72 flex-col gap-3 text-sm">
            <div class="flex flex-col gap-1.5">
              <span :id="scaleLabelId" class="font-medium">Scaling</span>
              <SelectButton
                v-model="scaleMode"
                :options="scaleOptions"
                option-label="label"
                option-value="value"
                :allow-empty="false"
                size="small"
                :aria-labelledby="scaleLabelId"
                :pt="{
                  pcToggleButton: {
                    root: { class: segmentTextOption('flex-1') },
                  },
                }"
              >
                <template #option="{ option }">
                  <span
                    v-tooltip.bottom="option.title"
                    class="whitespace-nowrap"
                  >
                    <span aria-hidden="true">{{ option.label }}</span>
                    <span class="sr-only">{{ option.title }}</span>
                  </span>
                </template>
              </SelectButton>
              <p v-if="!canResize" class="text-xs text-muted-color">
                This protocol keeps the remote screen size fixed.
              </p>
            </div>
            <div class="flex flex-col gap-1.5">
              <label
                :id="`${qualityId}-label`"
                :for="qualityId"
                class="font-medium"
                >Picture quality</label
              >
              <Select
                v-model="quality"
                :input-id="qualityId"
                append-to="self"
                :options="qualityOptions"
                option-label="label"
                option-value="value"
                size="small"
                :aria-labelledby="`${qualityId}-label`"
              />
            </div>
          </div>
        </Popover>

        <slot />

        <Button
          v-if="fullscreen"
          size="small"
          variant="text"
          severity="secondary"
          :aria-pressed="pinned"
          aria-label="Keep toolbar shown"
          :title="pinned ? 'Let the toolbar hide' : 'Keep the toolbar shown'"
          @click="pinned = !pinned"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: pinned ? 'pin-off' : 'pin' }"
            :size="15"
          />
        </Button>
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
        <Popover ref="helpPopover" @show="overlay(true)" @hide="overlay(false)">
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
