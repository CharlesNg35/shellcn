<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import InputNumber from "primevue/inputnumber";
import InputText from "primevue/inputtext";
import Select from "primevue/select";
import SelectButton from "primevue/selectbutton";
import {
  LOCAL_TIME_ZONE,
  PAGE_SIZES,
  UTC_TIME_ZONE,
  usePreferencesStore,
} from "../stores/preferences";
import {
  MAX_FONT_SIZE,
  MIN_FONT_SIZE,
} from "../panels/streaming/terminal/preferences";
import { formatDateTime } from "../utils/datetime";
import { useNotify } from "../composables/useNotify";
import AppIcon from "./AppIcon.vue";

const prefs = usePreferencesStore();
const notify = useNotify();

const textOptions = {
  root: "inline-flex flex-wrap gap-0.5 rounded-md border border-surface-300 bg-surface-0 p-0.5 dark:border-surface-700 dark:bg-surface-950",
  pcToggleButton: {
    root: "inline-flex h-7 cursor-pointer items-center justify-center gap-1.5 rounded px-2.5 text-xs font-medium text-surface-600 transition-colors hover:bg-surface-100 hover:text-surface-900 focus-visible:ring-2 focus-visible:ring-primary-500/40 focus-visible:outline-none data-[p-checked=true]:bg-surface-100 data-[p-checked=true]:text-surface-900 dark:text-surface-300 dark:hover:bg-surface-800 dark:hover:text-surface-0 dark:data-[p-checked=true]:bg-surface-800 dark:data-[p-checked=true]:text-surface-0",
    content: "inline-flex items-center gap-1.5",
    label: "",
  },
};

const themeOptions = [
  { label: "Light", value: "light", icon: "sun" },
  { label: "Dark", value: "dark", icon: "moon" },
  { label: "System", value: "system", icon: "monitor" },
];
const densityOptions = [
  { label: "Comfortable", value: "comfortable" },
  { label: "Compact", value: "compact" },
];
const dateFormatOptions = [
  { label: "Locale", value: "locale" },
  { label: "ISO 8601", value: "iso" },
  { label: "Relative", value: "relative" },
];
const keymapOptions = [
  { label: "Default", value: "default" },
  { label: "Vim", value: "vim" },
  { label: "Emacs", value: "emacs" },
];
const pageSizeOptions = PAGE_SIZES.map((size) => ({
  label: `${size} rows`,
  value: size,
}));

function supportedZones(): string[] {
  try {
    return Intl.supportedValuesOf("timeZone");
  } catch {
    return [];
  }
}
const timeZoneOptions = [
  { label: "Browser local time", value: LOCAL_TIME_ZONE },
  { label: "UTC", value: UTC_TIME_ZONE },
  ...supportedZones().map((zone) => ({
    label: zone.replace(/_/g, " "),
    value: zone,
  })),
];

const sample = computed(() =>
  formatDateTime(Date.now() - 5 * 60_000, {
    dateFormat: prefs.dateFormat,
    timeZone: prefs.timeZone,
  }),
);

function reset(): void {
  prefs.reset();
  notify.success("Preferences reset", "Defaults restored.");
}

const rowClass =
  "flex flex-wrap items-center justify-between gap-x-4 gap-y-2 px-4 py-3";
const labelClass = "text-sm font-medium text-surface-800 dark:text-surface-100";
const helpClass = "text-xs text-muted-color";
const groupTitleClass =
  "px-4 pt-3 pb-1 text-xs font-semibold tracking-wide text-muted-color uppercase";
</script>

<template>
  <section
    aria-labelledby="preferences-title"
    class="rounded-lg border border-surface-200 dark:border-surface-800"
    data-test="preferences"
  >
    <header
      class="flex items-center gap-3 border-b border-surface-200 px-4 py-3 dark:border-surface-800"
    >
      <AppIcon
        :icon="{ type: 'lucide', value: 'sliders-horizontal' }"
        :size="18"
        class="text-muted-color"
      />
      <h2
        id="preferences-title"
        class="min-w-0 flex-1 font-medium text-surface-800 dark:text-surface-100"
      >
        Preferences
      </h2>
      <Button
        type="button"
        severity="secondary"
        text
        size="small"
        data-test="preferences-reset"
        @click="reset"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'rotate-ccw' }" :size="14" />
        Reset to defaults
      </Button>
    </header>

    <div class="divide-y divide-surface-200 dark:divide-surface-800">
      <div role="group" aria-labelledby="pref-group-appearance">
        <p id="pref-group-appearance" :class="groupTitleClass">Appearance</p>
        <div :class="rowClass">
          <span id="pref-theme-label" :class="labelClass">Theme</span>
          <SelectButton
            v-model="prefs.theme"
            :options="themeOptions"
            option-label="label"
            option-value="value"
            :allow-empty="false"
            aria-labelledby="pref-theme-label"
            data-test="pref-theme"
            :pt="textOptions"
          >
            <template #option="{ option }">
              <AppIcon
                :icon="{ type: 'lucide', value: option.icon }"
                :size="14"
              />
              {{ option.label }}
            </template>
          </SelectButton>
        </div>
        <div :class="rowClass">
          <div class="min-w-0">
            <span id="pref-density-label" :class="labelClass">Density</span>
            <p :class="helpClass">Compact fits more rows on screen.</p>
          </div>
          <SelectButton
            v-model="prefs.density"
            :options="densityOptions"
            option-label="label"
            option-value="value"
            :allow-empty="false"
            aria-labelledby="pref-density-label"
            data-test="pref-density"
            :pt="textOptions"
          />
        </div>
      </div>

      <div role="group" aria-labelledby="pref-group-data">
        <p id="pref-group-data" :class="groupTitleClass">Data</p>
        <div :class="rowClass">
          <label
            id="pref-page-size-label"
            for="pref-page-size"
            :class="labelClass"
          >
            Default page size
          </label>
          <Select
            v-model="prefs.defaultPageSize"
            input-id="pref-page-size"
            aria-labelledby="pref-page-size-label"
            :options="pageSizeOptions"
            option-label="label"
            option-value="value"
            class="w-40"
            data-test="pref-page-size"
          />
        </div>
        <div :class="rowClass">
          <div class="min-w-0">
            <span id="pref-date-format-label" :class="labelClass">
              Date format
            </span>
            <p :class="helpClass" data-test="pref-date-sample">
              Example: {{ sample }}
            </p>
          </div>
          <SelectButton
            v-model="prefs.dateFormat"
            :options="dateFormatOptions"
            option-label="label"
            option-value="value"
            :allow-empty="false"
            aria-labelledby="pref-date-format-label"
            data-test="pref-date-format"
            :pt="textOptions"
          />
        </div>
        <div :class="rowClass">
          <label
            id="pref-time-zone-label"
            for="pref-time-zone"
            :class="labelClass"
            >Time zone</label
          >
          <Select
            v-model="prefs.timeZone"
            input-id="pref-time-zone"
            aria-labelledby="pref-time-zone-label"
            :options="timeZoneOptions"
            option-label="label"
            option-value="value"
            filter
            filter-placeholder="Search time zones"
            auto-filter-focus
            :virtual-scroller-options="{ itemSize: 32 }"
            class="w-64 max-w-full"
            data-test="pref-time-zone"
          />
        </div>
      </div>

      <div role="group" aria-labelledby="pref-group-terminal">
        <p id="pref-group-terminal" :class="groupTitleClass">Terminal</p>
        <div :class="rowClass">
          <div class="min-w-0">
            <label for="pref-terminal-font" :class="labelClass">
              Font family
            </label>
            <p :class="helpClass">
              Leave empty for the built-in monospace fonts.
            </p>
          </div>
          <InputText
            id="pref-terminal-font"
            :model-value="prefs.terminalFontFamily"
            placeholder="e.g. Fira Code"
            class="w-64 max-w-full"
            data-test="pref-terminal-font"
            @change="
              prefs.terminalFontFamily = (
                $event.target as HTMLInputElement
              ).value
            "
          />
        </div>
        <div :class="rowClass">
          <label for="pref-terminal-size" :class="labelClass">Font size</label>
          <div class="w-36">
            <InputNumber
              v-model="prefs.terminalFontSize"
              input-id="pref-terminal-size"
              :min="MIN_FONT_SIZE"
              :max="MAX_FONT_SIZE"
              :allow-empty="false"
              suffix=" px"
              show-buttons
              data-test="pref-terminal-size"
            />
          </div>
        </div>
      </div>

      <div role="group" aria-labelledby="pref-group-editor">
        <p id="pref-group-editor" :class="groupTitleClass">Editor</p>
        <div :class="rowClass">
          <div class="min-w-0">
            <span id="pref-keymap-label" :class="labelClass">Keymap</span>
            <p :class="helpClass">Applies to every code and query editor.</p>
          </div>
          <SelectButton
            v-model="prefs.editorKeymap"
            :options="keymapOptions"
            option-label="label"
            option-value="value"
            :allow-empty="false"
            aria-labelledby="pref-keymap-label"
            data-test="pref-keymap"
            :pt="textOptions"
          />
        </div>
      </div>
    </div>
  </section>
</template>
