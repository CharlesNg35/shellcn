<script setup lang="ts">
import { computed, ref, useId, watch } from "vue";
import Dialog from "primevue/dialog";
import Button from "primevue/button";
import InputText from "primevue/inputtext";
import Message from "primevue/message";
import { useClipboard } from "@vueuse/core";
import { dialogRoot, fieldLabel } from "@/primevue/preset";
import { closeShowOnce, showOnceResult } from "./showOnce";

const { copy, copied, isSupported } = useClipboard({ legacy: true });
const copiedIndex = ref<number | null>(null);
const baseId = useId();
const result = computed(() => showOnceResult.value);

watch(copied, (on) => {
  if (!on) copiedIndex.value = null;
});

async function copySecret(index: number, value: string): Promise<void> {
  await copy(value);
  copiedIndex.value = index;
}
</script>

<template>
  <Dialog
    :visible="!!result"
    modal
    :header="result?.title"
    :closable="true"
    :dismissable-mask="false"
    :pt="{ root: dialogRoot('max-w-xl') }"
    @update:visible="(v) => !v && closeShowOnce()"
  >
    <Message severity="warn" :closable="false" class="mb-4">
      Copy
      {{ result && result.secrets.length > 1 ? "these values" : "this value" }}
      now. It is shown only once and cannot be retrieved later.
    </Message>
    <div class="flex flex-col gap-3">
      <div v-for="(secret, i) in result?.secrets ?? []" :key="i">
        <label :for="`${baseId}-${i}`" :class="fieldLabel">{{
          secret.label
        }}</label>
        <div class="flex items-center gap-2">
          <InputText
            :id="`${baseId}-${i}`"
            :model-value="secret.value"
            readonly
            class="w-full font-mono"
            autocomplete="off"
            spellcheck="false"
            data-test="show-once-value"
            @focus="($event.target as HTMLInputElement).select()"
          />
          <Button
            v-if="isSupported"
            type="button"
            size="small"
            severity="secondary"
            :label="copiedIndex === i ? 'Copied' : 'Copy'"
            :aria-label="`Copy ${secret.label}`"
            @click="copySecret(i, secret.value)"
          />
        </div>
      </div>
    </div>
    <template #footer>
      <Button type="button" label="Done" @click="closeShowOnce()" />
    </template>
  </Dialog>
</template>
