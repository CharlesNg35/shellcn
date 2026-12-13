<script setup lang="ts">
import { nextTick, ref, useId, type ComponentPublicInstance } from "vue";
import Button from "primevue/button";
import ToggleSwitch from "primevue/toggleswitch";
import { useToast } from "primevue/usetoast";
import AppIcon from "@/components/AppIcon.vue";
import { writeClipboardText } from "./clipboardWrite";
import { SHELL_INTEGRATION, SHELL_RC_SNIPPETS } from "./osc7";
import { useTerminalPreferences } from "./preferences";

const emit = defineEmits<{ setUp: [] }>();
const prefs = useTerminalPreferences();
const toggleId = useId();
const previewId = useId();
const toast = useToast();
const reviewing = ref(false);
const sendButton = ref<ComponentPublicInstance | null>(null);
const setUpButton = ref<ComponentPublicInstance | null>(null);

function focusButton(button: ComponentPublicInstance | null): void {
  void nextTick(() => (button?.$el as HTMLElement | undefined)?.focus());
}

function review(open: boolean): void {
  reviewing.value = open;
  focusButton(open ? sendButton.value : setUpButton.value);
}

async function copy(label: string, text: string): Promise<void> {
  const ok = await writeClipboardText(text);
  toast.add(
    ok
      ? { severity: "success", summary: `Copied for ${label}`, life: 3000 }
      : { severity: "error", summary: "Copy failed", life: 5000 },
  );
}

function send(): void {
  reviewing.value = false;
  emit("setUp");
}
</script>

<template>
  <div
    class="space-y-2 border-t border-surface-200 pt-3 dark:border-surface-700"
    data-test="shell-integration"
  >
    <div class="flex items-start justify-between gap-3">
      <label :for="toggleId" class="text-surface-700 dark:text-surface-200">
        Report the shell's folder
        <span class="block text-xs text-muted-color">
          Types a one-line hook into each new session of a terminal that is
          declared to run a Unix shell, so a Files pane can follow your folder.
          Other terminals are never typed into.
        </span>
      </label>
      <ToggleSwitch
        class="mt-0.5 shrink-0"
        :input-id="toggleId"
        :model-value="prefs.preferences.value.shellIntegration"
        @update:model-value="prefs.toggle('shellIntegration')"
      />
    </div>

    <!-- v-show: a popover closes on a click whose target left the DOM. -->
    <div
      v-show="reviewing"
      class="space-y-2"
      data-test="shell-integration-review"
    >
      <p :id="previewId" class="text-xs text-muted-color">
        This line is typed into the active shell and run. It starts with a
        space, which keeps it out of history only if the shell ignores such
        lines (bash HISTCONTROL=ignorespace, zsh HIST_IGNORE_SPACE). Session
        recordings include it.
      </p>
      <pre
        class="max-h-32 overflow-auto rounded bg-surface-100 p-2 font-mono text-[11px] break-all whitespace-pre-wrap text-surface-700 dark:bg-surface-800 dark:text-surface-200"
        :aria-describedby="previewId"
        data-test="shell-integration-line"
        >{{ SHELL_INTEGRATION.trim() }}</pre>
      <div class="flex justify-end gap-1.5">
        <Button
          type="button"
          size="small"
          severity="secondary"
          variant="text"
          label="Cancel"
          @click="review(false)"
        />
        <Button
          ref="sendButton"
          type="button"
          size="small"
          label="Type into this shell"
          data-test="shell-integration-send"
          @click="send"
        />
      </div>
    </div>
    <div v-show="!reviewing" class="flex flex-wrap gap-1.5">
      <Button
        ref="setUpButton"
        type="button"
        size="small"
        severity="secondary"
        variant="outlined"
        label="Set up this shell…"
        data-test="shell-integration-now"
        @click="review(true)"
      >
        <template #icon>
          <AppIcon
            :icon="{ type: 'lucide', value: 'folder-sync' }"
            :size="14"
          />
        </template>
      </Button>
      <Button
        v-for="(text, label) in SHELL_RC_SNIPPETS"
        :key="label"
        type="button"
        size="small"
        severity="secondary"
        variant="text"
        :label="`Copy for ${label.split(' (')[0]}`"
        :title="`Add to ${label.split(' (')[1]?.slice(0, -1)} to report the folder in every session`"
        @click="copy(label, text)"
      >
        <template #icon>
          <AppIcon :icon="{ type: 'lucide', value: 'copy' }" :size="14" />
        </template>
      </Button>
    </div>
  </div>
</template>
