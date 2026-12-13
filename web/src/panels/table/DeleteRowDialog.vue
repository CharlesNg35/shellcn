<script setup lang="ts">
import Dialog from "primevue/dialog";
import Button from "primevue/button";
import { dialogRoot } from "@/primevue/preset";
import AppIcon from "@/components/AppIcon.vue";

defineProps<{
  visible: boolean;
  label: string;
  busy: boolean;
  error: string | null;
}>();
const emit = defineEmits<{ cancel: []; confirm: [] }>();
</script>

<template>
  <Dialog
    :visible="visible"
    modal
    header="Delete row"
    :dismissable-mask="!busy"
    :closable="!busy"
    :pt="{ root: dialogRoot('max-w-md') }"
    @update:visible="(v) => !v && emit('cancel')"
  >
    <div class="flex items-start gap-3">
      <div
        class="mt-0.5 flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-rose-500/10 text-rose-500"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'trash-2' }" :size="18" />
      </div>
      <div class="min-w-0">
        <p class="text-sm font-medium text-surface-900 dark:text-surface-50">
          Delete this row?
        </p>
        <p class="mt-1 text-sm text-surface-500 dark:text-surface-400">
          This change is permanent and cannot be undone.
        </p>
        <p
          v-if="label"
          class="mt-3 truncate rounded-md border border-surface-200 bg-surface-50 px-2 py-1.5 font-mono text-xs text-surface-600 dark:border-surface-800 dark:bg-surface-900 dark:text-surface-300"
          :title="label"
        >
          {{ label }}
        </p>
        <p v-if="error" class="mt-3 text-sm text-red-500">
          {{ error }}
        </p>
      </div>
    </div>
    <template #footer>
      <Button
        type="button"
        size="small"
        label="Cancel"
        severity="secondary"
        :disabled="busy"
        @click="emit('cancel')"
      />
      <Button
        type="button"
        size="small"
        label="Delete"
        severity="danger"
        :loading="busy"
        :disabled="busy"
        autofocus
        @click="emit('confirm')"
      />
    </template>
  </Dialog>
</template>
