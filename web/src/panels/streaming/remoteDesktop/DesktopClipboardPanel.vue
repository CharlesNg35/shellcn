<script setup lang="ts">
import { ref, useId } from "vue";
import Button from "primevue/button";
import Textarea from "primevue/textarea";
import ToggleSwitch from "primevue/toggleswitch";
import { useClipboard } from "@vueuse/core";
import { CLIPBOARD_LIMIT_LABEL, tooLargeToSend } from "./clipboardLimit";

const props = defineProps<{
  syncsClipboard: boolean;
  remoteText: string;
  remoteTooLarge?: boolean;
  error: string | null;
  disabled?: boolean;
}>();
const emit = defineEmits<{
  send: [text: string];
  type: [text: string];
  readLocal: [];
}>();

const text = defineModel<string>({ default: "" });
const autoSync = defineModel<boolean>("autoSync", { default: false });
const inputId = useId();
const autoSyncId = useId();
const { copy, copied } = useClipboard({ legacy: true });
const sent = ref<"clipboard" | "typed" | "too-large" | null>(null);

function deliver(kind: "clipboard" | "typed"): void {
  if (!text.value) return;
  if (kind === "clipboard" && tooLargeToSend(text.value)) {
    sent.value = "too-large";
    return;
  }
  if (kind === "clipboard") emit("send", text.value);
  else emit("type", text.value);
  sent.value = kind;
}
</script>

<template>
  <div class="flex w-80 flex-col gap-3 text-sm">
    <div class="flex flex-col gap-1.5">
      <div class="flex items-center justify-between">
        <label :for="inputId" class="font-medium">Send text</label>
        <Button
          size="small"
          variant="text"
          label="Paste from my clipboard"
          :disabled="props.disabled"
          @click="emit('readLocal')"
        />
      </div>
      <Textarea
        :id="inputId"
        v-model="text"
        rows="3"
        :disabled="props.disabled"
        placeholder="Text to paste into the remote desktop"
        @input="sent = null"
      />
      <p v-if="props.error" class="text-xs text-rose-500" role="alert">
        {{ props.error }}
      </p>
      <div class="flex flex-wrap justify-end gap-2">
        <Button
          size="small"
          severity="secondary"
          outlined
          label="Type it"
          :disabled="props.disabled || !text"
          @click="deliver('typed')"
        />
        <Button
          v-if="props.syncsClipboard"
          size="small"
          label="Send to remote clipboard"
          :disabled="props.disabled || !text"
          @click="deliver('clipboard')"
        />
      </div>
      <p class="text-xs text-muted-color" role="status" aria-live="polite">
        <template v-if="sent === 'clipboard'"
          >Sent. Paste it on the remote side (usually Ctrl+V).</template
        >
        <span v-else-if="sent === 'too-large'" class="text-rose-500"
          >Too large to send: the clipboard limit is
          {{ CLIPBOARD_LIMIT_LABEL }}. Nothing was sent.</span
        >
        <template v-else-if="sent === 'typed'"
          >Typed into the focused remote field.</template
        >
        <template v-else-if="!props.syncsClipboard"
          >This protocol has no shared clipboard, so text is typed as
          keystrokes.</template
        >
      </p>
    </div>
    <div
      v-if="props.syncsClipboard"
      class="flex flex-col gap-1.5 border-t border-surface-200 pt-3 dark:border-surface-800"
    >
      <div class="flex items-center justify-between">
        <span class="font-medium">Remote clipboard</span>
        <Button
          size="small"
          variant="text"
          :label="copied ? 'Copied' : 'Copy'"
          :disabled="!props.remoteText"
          @click="copy(props.remoteText)"
        />
      </div>
      <pre
        class="max-h-28 overflow-auto rounded-md bg-surface-100 p-2 text-xs break-all whitespace-pre-wrap dark:bg-surface-800"
        data-testid="remote-clipboard"
        >{{
          props.remoteTooLarge
            ? `The last remote copy is larger than ${CLIPBOARD_LIMIT_LABEL}, too large to show or sync. Copy less on the remote side.`
            : props.remoteText || "Nothing copied on the remote side yet."
        }}</pre>
      <div class="mt-1 flex items-start justify-between gap-3">
        <label :for="autoSyncId" class="text-surface-700 dark:text-surface-200">
          Sync clipboard automatically
          <span class="block text-xs text-muted-color">
            Remote copies go straight to this computer's clipboard, and yours is
            sent when you return to the desktop. Only for desktops you trust.
          </span>
        </label>
        <ToggleSwitch
          v-model="autoSync"
          class="mt-0.5 shrink-0"
          :input-id="autoSyncId"
          :disabled="props.disabled"
        />
      </div>
    </div>
  </div>
</template>
