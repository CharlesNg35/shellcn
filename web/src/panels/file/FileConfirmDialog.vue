<script setup lang="ts">
import Button from "primevue/button";
import Dialog from "primevue/dialog";

withDefaults(
  defineProps<{
    header: string;
    confirmLabel?: string;
    busy?: boolean;
  }>(),
  { confirmLabel: "Delete", busy: false },
);
const visible = defineModel<boolean>("visible", { default: false });
const emit = defineEmits<{ confirm: [] }>();
</script>

<template>
  <Dialog v-model:visible="visible" modal :header="header">
    <div class="mb-4 max-w-96 text-sm text-surface-600 dark:text-surface-300">
      <slot />
    </div>
    <div class="flex justify-end gap-2">
      <Button
        type="button"
        label="Cancel"
        severity="secondary"
        outlined
        autofocus
        :disabled="busy"
        @click="visible = false"
      />
      <Button
        type="button"
        :label="confirmLabel"
        severity="danger"
        :loading="busy"
        :disabled="busy"
        @click="emit('confirm')"
      />
    </div>
  </Dialog>
</template>
