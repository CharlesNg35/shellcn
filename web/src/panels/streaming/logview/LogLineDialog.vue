<script setup lang="ts">
import { computed, ref, watch } from "vue";
import Button from "primevue/button";
import Dialog from "primevue/dialog";
import SelectButton from "primevue/selectbutton";
import { useNotify } from "@/composables/useNotify";
import { dialogRoot } from "@/primevue/preset";
import { writeClipboardText } from "../terminal/clipboardWrite";
import { fullText, type LogLine } from "./logLine";
import { logJson } from "./logJson";
import { jsonTokens } from "./jsonTokens";
import { formatLogTime, levelBadgeClass, sourceClass } from "./logFormat";

const props = defineProps<{ line: LogLine | null }>();
const emit = defineEmits<{ close: [] }>();
const notify = useNotify();

const text = computed(() => (props.line ? fullText(props.line) : ""));
const json = computed(() => (props.line ? logJson(text.value) : null));
const pretty = computed(() =>
  json.value === null ? "" : JSON.stringify(json.value, null, 2),
);
const view = ref<"pretty" | "raw">("pretty");
watch(
  () => props.line,
  () => (view.value = "pretty"),
);
const showPretty = computed(
  () => json.value !== null && view.value === "pretty",
);
const tokens = computed(() =>
  showPretty.value ? jsonTokens(pretty.value) : [],
);
const header = computed(() =>
  json.value !== null
    ? "Log line"
    : `Log line (${text.value.length.toLocaleString()} characters)`,
);
const VIEWS = [
  { label: "Pretty", value: "pretty" },
  { label: "Raw", value: "raw" },
];

async function copy(): Promise<void> {
  const value = showPretty.value ? pretty.value : text.value;
  if (await writeClipboardText(value)) {
    notify.success("Copied", "The line is on the clipboard.");
  } else {
    notify.error("Copy failed", "The browser refused clipboard access.");
  }
}
</script>

<template>
  <Dialog
    :visible="line !== null"
    modal
    dismissable-mask
    :header="header"
    :pt="{ root: dialogRoot('max-w-4xl w-[90vw]') }"
    @update:visible="(open: boolean) => !open && emit('close')"
  >
    <div
      v-if="line"
      class="mb-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs"
    >
      <span
        v-if="line.ts !== undefined"
        class="text-surface-600 tabular-nums dark:text-surface-300"
        :title="line.tsText"
        >{{ formatLogTime(line.ts) }}</span
      >
      <span
        v-if="line.level"
        class="font-semibold uppercase"
        :class="levelBadgeClass[line.level]"
        >{{ line.level }}</span
      >
      <span
        v-if="line.source"
        class="font-medium"
        :class="sourceClass(line.source)"
        >{{ line.source }}</span
      >
      <SelectButton
        v-if="json !== null"
        v-model="view"
        :options="VIEWS"
        option-label="label"
        option-value="value"
        :allow-empty="false"
        aria-label="Line view"
        class="ml-auto"
        data-test="log-line-view"
        :pt="{
          pcToggleButton: {
            root: { class: 'w-auto px-2 text-xs font-medium' },
          },
        }"
      >
        <template #option="{ option }">{{ option.label }}</template>
      </SelectButton>
    </div>
    <pre
      v-if="showPretty"
      class="max-h-[60vh] overflow-auto rounded-md bg-surface-50 p-3 font-mono text-xs whitespace-pre text-surface-800 dark:bg-surface-900 dark:text-surface-100"
      data-test="log-json"
    ><span v-for="(t, i) in tokens" :key="i" :class="t.class">{{ t.text }}</span></pre>
    <pre
      v-else
      class="max-h-[60vh] overflow-auto rounded-md bg-surface-50 p-3 font-mono text-xs break-all whitespace-pre-wrap text-surface-800 dark:bg-surface-900 dark:text-surface-100"
      data-test="log-full-line"
      >{{ text }}</pre>
    <template #footer>
      <Button
        type="button"
        severity="secondary"
        :label="showPretty ? 'Copy JSON' : 'Copy line'"
        data-test="log-copy-line"
        @click="copy"
      />
      <Button type="button" label="Close" @click="emit('close')" />
    </template>
  </Dialog>
</template>
