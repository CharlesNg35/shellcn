<script setup lang="ts">
import { computed } from "vue";
import Dialog from "primevue/dialog";
import DataTable from "primevue/datatable";
import Column from "primevue/column";
import Button from "primevue/button";
import Message from "primevue/message";
import { dialogRoot } from "@/primevue/preset";
import { bulkResult as result, type BulkTargetOutcome } from "./bulkResult";

function close(): void {
  result.value = null;
}

const failed = computed(
  () => result.value?.outcomes.filter((o) => o.error).length ?? 0,
);
const total = computed(() => result.value?.outcomes.length ?? 0);
// Failures first, so the rows that need attention are on top.
const rows = computed(() =>
  [...(result.value?.outcomes ?? [])].sort(
    (a, b) => Number(Boolean(b.error)) - Number(Boolean(a.error)),
  ),
);
</script>

<template>
  <Dialog
    :visible="!!result"
    modal
    :header="
      result ? `${result.action}: ${total - failed} of ${total} succeeded` : ''
    "
    :pt="{ root: dialogRoot('max-w-2xl') }"
    @update:visible="(open: boolean) => !open && close()"
  >
    <div class="flex min-w-0 flex-col gap-3">
      <Message v-if="failed" severity="warn">
        {{ failed }} of {{ total }} failed. Successful items were not rolled
        back.
      </Message>
      <DataTable
        :value="rows"
        scrollable
        scroll-height="20rem"
        size="small"
        aria-label="Results per item"
      >
        <Column header="Item">
          <template #body="{ data }">
            <span class="font-mono text-xs">{{
              (data as BulkTargetOutcome).name
            }}</span>
          </template>
        </Column>
        <Column header="Result">
          <template #body="{ data }">
            <span
              v-if="(data as BulkTargetOutcome).error"
              class="text-sm text-rose-600 dark:text-rose-400"
            >
              {{ (data as BulkTargetOutcome).error }}
            </span>
            <span v-else class="text-sm text-emerald-600 dark:text-emerald-400"
              >Succeeded</span
            >
          </template>
        </Column>
      </DataTable>
    </div>
    <template #footer>
      <Button type="button" label="Done" autofocus @click="close" />
    </template>
  </Dialog>
</template>
