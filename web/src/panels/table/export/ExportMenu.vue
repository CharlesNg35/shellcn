<script setup lang="ts">
import { computed, useTemplateRef } from "vue";
import Button from "primevue/button";
import Menu from "primevue/menu";
import type { MenuItem } from "primevue/menuitem";
import type { Row } from "@/types/projection";
import AppIcon from "@/components/AppIcon.vue";
import { exportRecords, type ExportFormat } from "../../shared/exportData";
import { useExportAll, type ExportAllOptions } from "./useExportAll";

const props = defineProps<{
  // iconOnly drops the label (kept as tooltip); collapsed renders only the
  // menu, opened through toggle() from a host's "more" menu.
  iconOnly?: boolean;
  collapsed?: boolean;
  name: string;
  columns: string[];
  // The loaded page and where it sits in the view.
  rows: Row[];
  first: number;
  total?: number;
  hasMore: boolean;
  connectionId: string;
  startExport: ExportAllOptions["start"];
}>();

const menu = useTemplateRef<InstanceType<typeof Menu>>("menu");

function toggle(event: Event, target?: HTMLElement): void {
  menu.value?.toggle(event, target);
}

defineExpose({ toggle });

const exportAll = useExportAll({
  name: () => props.name,
  columns: () => props.columns,
  connectionId: () => props.connectionId,
  start: (spec, onError) => props.startExport(spec, onError),
});

function exportPage(format: ExportFormat): void {
  exportRecords(
    props.name,
    props.columns,
    props.rows as Record<string, unknown>[],
    format,
  );
}

const range = computed(() =>
  props.rows.length
    ? `rows ${props.first + 1}–${props.first + props.rows.length}`
    : "rows",
);

// Every row is worth paging for only when the view has more than this page.
const moreThanLoaded = computed(
  () =>
    props.hasMore ||
    props.first > 0 ||
    (props.total !== undefined && props.total > props.rows.length),
);

const items = computed<MenuItem[]>(() => {
  if (exportAll.phase.value === "preparing")
    return [
      { label: "Preparing the export…", disabled: true },
      { label: "Cancel export", command: exportAll.cancel },
    ];
  if (exportAll.running.value)
    return [
      {
        label: `Cancel export (${exportAll.fetched.value.toLocaleString()} rows written)`,
        command: exportAll.cancel,
      },
    ];
  const page = [
    {
      label: `Export ${range.value} as CSV`,
      command: () => exportPage("csv"),
    },
    {
      label: `Export ${range.value} as JSON`,
      command: () => exportPage("json"),
    },
  ];
  if (!moreThanLoaded.value) return page;
  return [
    { label: "This page", items: page },
    {
      label: "All rows in this view",
      items: [
        {
          label: "Export all rows as CSV",
          command: () => void exportAll.run("csv"),
        },
        {
          label: "Export all rows as JSON",
          command: () => void exportAll.run("json"),
        },
        {
          label: "Export all rows as NDJSON",
          command: () => void exportAll.run("ndjson"),
        },
      ],
    },
  ];
});
</script>

<template>
  <Button
    v-if="!collapsed"
    v-tooltip.bottom="iconOnly ? 'Export rows' : undefined"
    type="button"
    size="small"
    severity="secondary"
    :disabled="!rows.length"
    :title="iconOnly ? undefined : 'Export rows'"
    :aria-label="iconOnly ? 'Export rows' : undefined"
    aria-haspopup="true"
    data-test="table-export"
    :aria-busy="exportAll.running.value"
    @click="menu?.toggle($event)"
  >
    <AppIcon
      :icon="{ type: 'lucide', value: 'download' }"
      :size="14"
      :loading="exportAll.running.value"
    />
    <span v-if="!iconOnly">{{
      exportAll.phase.value === "preparing"
        ? "Preparing export…"
        : exportAll.running.value
          ? `Exporting ${exportAll.fetched.value.toLocaleString()}…`
          : "Export"
    }}</span>
  </Button>
  <Menu ref="menu" :model="items" popup data-test="table-export-menu" />
</template>
