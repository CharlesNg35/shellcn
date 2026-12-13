<script setup lang="ts">
import AppAlert from "@/components/AppAlert.vue";
import type { BulkDeleteFailure } from "./composables/useFileMutations";

defineProps<{ deleteAttempted: number }>();
const uploadWarning = defineModel<string>("uploadWarning", { default: "" });
const deleteFailures = defineModel<BulkDeleteFailure[]>("deleteFailures", {
  default: () => [],
});
</script>

<template>
  <div
    v-if="uploadWarning"
    class="shrink-0 border-b border-surface-200 px-3 py-2 dark:border-surface-800"
  >
    <AppAlert
      tone="warning"
      title="Upload blocked"
      closable
      @close="uploadWarning = ''"
    >
      {{ uploadWarning }}
    </AppAlert>
  </div>

  <div
    v-if="deleteFailures.length"
    class="shrink-0 border-b border-surface-200 px-3 py-2 dark:border-surface-800"
  >
    <AppAlert
      tone="danger"
      :title="`Deleted ${deleteAttempted - deleteFailures.length} of ${deleteAttempted}`"
      closable
      @close="deleteFailures = []"
    >
      <p>The items that could not be deleted are still selected.</p>
      <ul class="mt-1 list-disc pl-5">
        <li v-for="failure in deleteFailures" :key="failure.entry.path">
          <span class="font-medium">{{ failure.entry.name }}</span
          >:
          {{ failure.message }}
        </li>
      </ul>
    </AppAlert>
  </div>
</template>
