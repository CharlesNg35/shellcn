<script setup lang="ts">
import { computed, ref, watch } from "vue";
import Button from "primevue/button";
import Dialog from "primevue/dialog";
import InputText from "primevue/inputtext";
import { dialogRoot } from "@/primevue/preset";

const props = defineProps<{
  mode: "rename" | "duplicate";
  current: string;
  busy: boolean;
}>();
const visible = defineModel<boolean>("visible", { default: false });
const emit = defineEmits<{ submit: [name: string] }>();

// Key names are byte strings: spaces at either end are part of the name, so
// nothing here trims.
const name = ref("");
watch(visible, (open) => {
  if (open)
    name.value =
      props.mode === "duplicate" ? `${props.current}:copy` : props.current;
});

const header = computed(() =>
  props.mode === "rename" ? "Rename key" : "Duplicate key",
);
const help = computed(() =>
  props.mode === "rename"
    ? "The key keeps its value and expiry. Renaming fails if a key with the new name exists."
    : "Copies the value and expiry to a new key. An existing key is never replaced.",
);
const canSubmit = computed(
  () => Boolean(name.value) && name.value !== props.current && !props.busy,
);

function submit(): void {
  if (canSubmit.value) emit("submit", name.value);
}

function selectAll(event: FocusEvent): void {
  (event.target as HTMLInputElement).select();
}
</script>

<template>
  <Dialog
    v-model:visible="visible"
    modal
    :header="header"
    :pt="{ root: dialogRoot('max-w-lg') }"
  >
    <form class="flex flex-col gap-3" @submit.prevent="submit">
      <p class="truncate text-xs text-surface-500 dark:text-surface-400">
        From <span class="font-mono">{{ current }}</span>
      </p>
      <InputText
        v-model="name"
        autofocus
        class="w-full font-mono"
        aria-label="New key name"
        spellcheck="false"
        autocomplete="off"
        @focus="selectAll"
      />
      <p class="text-xs text-surface-500 dark:text-surface-400">{{ help }}</p>
      <div class="flex justify-end gap-2">
        <Button
          type="button"
          label="Cancel"
          severity="secondary"
          outlined
          :disabled="busy"
          @click="visible = false"
        />
        <Button
          type="submit"
          :label="mode === 'rename' ? 'Rename' : 'Duplicate'"
          :loading="busy"
          :disabled="!canSubmit"
        />
      </div>
    </form>
  </Dialog>
</template>
