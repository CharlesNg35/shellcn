<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import Dialog from "primevue/dialog";
import { useNotify } from "@/composables/useNotify";
import { dialogRoot } from "@/primevue/preset";
import { writeClipboardText } from "../terminal/clipboardWrite";
import { fullText, type LogLine } from "./logLine";

const props = defineProps<{ line: LogLine | null }>();
const emit = defineEmits<{ close: [] }>();
const notify = useNotify();

const text = computed(() => (props.line ? fullText(props.line) : ""));
const header = computed(
  () => `Full log line (${text.value.length.toLocaleString()} characters)`,
);

async function copy(): Promise<void> {
  if (await writeClipboardText(text.value)) {
    notify.success("Copied", "The full line is on the clipboard.");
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
    <pre
      class="max-h-[60vh] overflow-auto rounded-md bg-surface-50 p-3 font-mono text-xs break-all whitespace-pre-wrap text-surface-800 dark:bg-surface-900 dark:text-surface-100"
      data-test="log-full-line"
      >{{ text }}</pre
    >
    <template #footer>
      <Button
        type="button"
        severity="secondary"
        label="Copy line"
        data-test="log-copy-line"
        @click="copy"
      />
      <Button type="button" label="Close" @click="emit('close')" />
    </template>
  </Dialog>
</template>
