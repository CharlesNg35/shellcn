<script setup lang="ts">
import Button from "primevue/button";
import Dialog from "primevue/dialog";
import AppIcon from "@/components/AppIcon.vue";
import { dialogRoot } from "@/primevue/preset";

defineProps<{ keyName: string; message: string; busy: boolean }>();
const visible = defineModel<boolean>("visible", { default: false });
const emit = defineEmits<{ reload: []; overwrite: [] }>();
</script>

<template>
  <Dialog
    v-model:visible="visible"
    modal
    header="This key changed since you opened it"
    :pt="{ root: dialogRoot('max-w-lg') }"
  >
    <div class="flex gap-3">
      <AppIcon
        :icon="{ type: 'lucide', value: 'triangle-alert' }"
        :size="20"
        class="mt-0.5 shrink-0 text-amber-500"
      />
      <div class="flex min-w-0 flex-col gap-2 text-sm">
        <p>
          Someone else changed
          <span class="font-mono break-all">{{ keyName }}</span> after you
          loaded it. Saving now would replace their change.
        </p>
        <p
          v-if="message"
          class="text-xs text-surface-500 dark:text-surface-400"
        >
          {{ message }}
        </p>
        <p class="text-xs text-surface-500 dark:text-surface-400">
          Reload shows the current value and discards your edits. Overwrite
          keeps your version.
        </p>
      </div>
    </div>
    <template #footer>
      <Button
        type="button"
        label="Cancel"
        severity="secondary"
        text
        :disabled="busy"
        @click="visible = false"
      />
      <Button
        type="button"
        label="Reload"
        severity="secondary"
        outlined
        :disabled="busy"
        autofocus
        @click="emit('reload')"
      />
      <Button
        type="button"
        label="Overwrite"
        severity="danger"
        :loading="busy"
        :disabled="busy"
        @click="emit('overwrite')"
      />
    </template>
  </Dialog>
</template>
