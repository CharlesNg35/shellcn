<script setup lang="ts">
import { computed } from "vue";
import Dialog from "primevue/dialog";
import DataTable from "primevue/datatable";
import Column from "primevue/column";
import Button from "primevue/button";
import Message from "primevue/message";
import Tag from "primevue/tag";
import AppIcon from "@/components/AppIcon.vue";
import { dialogRoot } from "@/primevue/preset";
import { bulkResult as result, type BulkTargetOutcome } from "./bulkResult";

function close(): void {
  result.value = null;
}

const failed = computed(
  () => result.value?.outcomes.filter((o) => o.error).length ?? 0,
);
const targetHeader = computed(() => {
  const one = result.value?.noun.one ?? "item";
  return one[0].toUpperCase() + one.slice(1);
});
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
      result ? `${result.title}: ${total - failed} of ${total} succeeded` : ''
    "
    :pt="{ root: dialogRoot('max-w-2xl') }"
    @update:visible="(open: boolean) => !open && close()"
  >
    <div class="flex min-w-0 flex-col gap-3">
      <Message v-if="failed" severity="warn">
        {{ failed }} of {{ total }} failed. Successful
        {{ result?.noun.other }} were not rolled back.
      </Message>
      <DataTable
        :value="rows"
        scrollable
        scroll-height="20rem"
        size="small"
        aria-label="Results per item"
      >
        <Column :header="targetHeader">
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
              class="flex items-start gap-2 text-sm text-rose-700 dark:text-rose-300"
            >
              <AppIcon
                :icon="{ type: 'lucide', value: 'circle-x' }"
                :size="15"
                class="mt-0.5 shrink-0"
              />
              <span class="min-w-0">
                <Tag
                  v-if="(data as BulkTargetOutcome).kind"
                  severity="danger"
                  :value="(data as BulkTargetOutcome).kind"
                  class="mr-1.5 align-middle"
                />
                {{ (data as BulkTargetOutcome).error }}
              </span>
            </span>
            <span
              v-else
              class="flex items-center gap-2 text-sm text-emerald-700 dark:text-emerald-300"
            >
              <AppIcon
                :icon="{ type: 'lucide', value: 'circle-check' }"
                :size="15"
                class="shrink-0"
              />
              Succeeded
            </span>
          </template>
        </Column>
      </DataTable>
    </div>
    <template #footer>
      <Button type="button" label="Done" autofocus @click="close" />
    </template>
  </Dialog>
</template>
