<script setup lang="ts">
import Button from "primevue/button";
import Dialog from "primevue/dialog";
import InputText from "primevue/inputtext";
import { computed, ref, useId, watch } from "vue";
import { fieldHelp, fieldLabel } from "@/primevue/preset";
import { phraseMatches } from "../shared/typedPhrase";

const props = withDefaults(
  defineProps<{
    header: string;
    confirmLabel?: string;
    cancelLabel?: string;
    busy?: boolean;
    // When set, the user types it before the confirm button enables.
    phrase?: string;
    phraseHint?: string;
  }>(),
  {
    confirmLabel: "Delete",
    cancelLabel: "Cancel",
    busy: false,
    phrase: "",
    phraseHint: "Type it exactly as shown.",
  },
);
const visible = defineModel<boolean>("visible", { default: false });
const emit = defineEmits<{ confirm: [] }>();

const typed = ref("");
const typedId = useId();
const matches = computed(() => phraseMatches(typed.value, props.phrase));

watch(visible, (open) => {
  if (open) typed.value = "";
});

function confirm(): void {
  if (!props.busy && matches.value) emit("confirm");
}
</script>

<template>
  <Dialog v-model:visible="visible" modal :header="header">
    <div class="mb-4 max-w-96 text-sm text-surface-600 dark:text-surface-300">
      <slot />
    </div>
    <div v-if="phrase" class="mb-4 flex max-w-96 min-w-0 flex-col gap-1.5">
      <label :for="typedId" :class="fieldLabel">
        Type
        <strong class="font-mono break-all select-all">{{ phrase }}</strong>
        to confirm
      </label>
      <InputText
        :id="typedId"
        v-model="typed"
        autocomplete="off"
        spellcheck="false"
        autofocus
        :aria-describedby="`${typedId}-help`"
        @keydown.enter.prevent="confirm"
      />
      <p :id="`${typedId}-help`" :class="fieldHelp">
        {{ phraseHint }}
      </p>
    </div>
    <div class="flex justify-end gap-2">
      <Button
        type="button"
        :label="cancelLabel"
        severity="secondary"
        outlined
        :autofocus="!phrase"
        :disabled="busy"
        @click="visible = false"
      />
      <slot name="actions" />
      <Button
        type="button"
        :label="confirmLabel"
        severity="danger"
        :loading="busy"
        :disabled="busy || !matches"
        @click="confirm"
      />
    </div>
  </Dialog>
</template>
