<script setup lang="ts">
import Dialog from "primevue/dialog";
import Button from "primevue/button";
import { dialogRoot } from "@/primevue/preset";

defineProps<{
  output: { title: string; output: string; truncated: boolean } | null;
}>();
const emit = defineEmits<{ close: [] }>();
</script>

<template>
  <Dialog
    :visible="!!output"
    modal
    :header="output?.title"
    :dismissable-mask="true"
    :pt="{ root: dialogRoot('max-w-3xl') }"
    @update:visible="(v) => !v && emit('close')"
  >
    <pre
      class="max-h-[60vh] overflow-auto rounded-lg bg-surface-50 p-4 text-xs leading-relaxed text-surface-800 dark:bg-surface-950 dark:text-surface-100"
      >{{ output?.output || "(no output)" }}</pre
    >
    <p v-if="output?.truncated" class="mt-2 text-xs text-amber-500">
      Output truncated.
    </p>
    <template #footer>
      <Button
        type="button"
        size="small"
        label="Close"
        severity="secondary"
        @click="emit('close')"
      />
    </template>
  </Dialog>
</template>
