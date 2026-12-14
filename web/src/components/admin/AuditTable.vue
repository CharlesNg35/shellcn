<script setup lang="ts">
import Column from "primevue/column";
import DataTable from "primevue/datatable";
import AuditFilterBar from "./AuditFilterBar.vue";
import AuditExportMenu from "./AuditExportMenu.vue";
import type { AuditEntry, AuditFilters } from "@/types/projection";

withDefaults(
  defineProps<{
    items: AuditEntry[];
    total: number;
    rows: number;
    first: number;
    filters?: AuditFilters;
    loading?: boolean;
    // Where every row matching the filters can be exported from.
    exportPath?: string;
  }>(),
  { filters: () => ({}), loading: false, exportPath: undefined },
);
const emit = defineEmits<{
  page: [event: { first: number; rows: number }];
  filter: [filters: AuditFilters];
  exported: [];
}>();

const resultClass: Record<string, string> = {
  allowed: "text-emerald-700 dark:text-emerald-400",
  denied: "text-amber-700 dark:text-amber-400",
  error: "text-rose-600 dark:text-rose-300",
};

function onPage(e: { first: number; rows: number }): void {
  emit("page", { first: e.first, rows: e.rows });
}

function onFilter(filters: AuditFilters): void {
  emit("filter", filters);
}

function formatTime(iso: string): string {
  return new Date(iso).toLocaleString();
}
</script>

<template>
  <div class="@container flex min-h-0 flex-1 flex-col gap-3">
    <AuditFilterBar :filters="filters" @apply="onFilter">
      <template v-if="exportPath" #actions>
        <AuditExportMenu
          :path="exportPath"
          :filters="filters"
          @exported="emit('exported')"
        />
      </template>
    </AuditFilterBar>

    <DataTable
      :value="items"
      lazy
      paginator
      :rows="rows"
      :first="first"
      :total-records="total"
      :loading="loading"
      scrollable
      scroll-height="flex"
      class="min-h-0"
      @page="onPage"
    >
      <Column header="Time">
        <template #body="{ data }">
          <span
            class="text-sm text-surface-600 @3xl:whitespace-nowrap dark:text-surface-300"
          >
            {{ formatTime((data as AuditEntry).time) }}
          </span>
        </template>
      </Column>
      <Column header="Event">
        <template #body="{ data }">
          <span class="wrap-anywhere">{{ (data as AuditEntry).event }}</span>
        </template>
      </Column>
      <Column header="Result">
        <template #body="{ data }">
          <span
            class="text-xs font-medium capitalize"
            :class="resultClass[(data as AuditEntry).result]"
          >
            {{ (data as AuditEntry).result }}
          </span>
        </template>
      </Column>
      <Column header="Risk">
        <template #body="{ data }">
          <span class="text-muted-color capitalize">
            {{ (data as AuditEntry).risk || "—" }}
          </span>
        </template>
      </Column>
      <Column header="From">
        <template #body="{ data }">
          <span class="text-muted-color tabular-nums">
            {{ (data as AuditEntry).remoteAddr || "—" }}
          </span>
        </template>
      </Column>
      <template #empty>No activity.</template>
    </DataTable>
  </div>
</template>
