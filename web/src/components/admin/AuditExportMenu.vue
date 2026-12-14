<script setup lang="ts">
import { useTemplateRef } from "vue";
import Button from "primevue/button";
import Menu from "primevue/menu";
import type { MenuItem } from "primevue/menuitem";
import AppIcon from "../AppIcon.vue";
import type { AuditFilters } from "@/types/projection";
import { useAuditExport, type AuditExportFormat } from "./useAuditExport";

const props = defineProps<{ path: string; filters: AuditFilters }>();
const emit = defineEmits<{ exported: [] }>();

const menu = useTemplateRef<InstanceType<typeof Menu>>("menu");
const exporter = useAuditExport(
  () => props.path,
  () => emit("exported"),
);

function item(label: string, format: AuditExportFormat): MenuItem {
  return { label, command: () => void exporter.run(format, props.filters) };
}

const items: MenuItem[] = [
  item("Export as CSV", "csv"),
  item("Export as JSON", "json"),
  item("Export as NDJSON", "ndjson"),
];
</script>

<template>
  <Button
    type="button"
    size="small"
    severity="secondary"
    variant="outlined"
    aria-haspopup="true"
    data-testid="audit-export"
    :aria-busy="exporter.running.value"
    :disabled="exporter.running.value"
    @click="menu?.toggle($event)"
  >
    <AppIcon
      :icon="{ type: 'lucide', value: 'download' }"
      :size="14"
      :loading="exporter.running.value"
    />
    {{ exporter.running.value ? "Exporting…" : "Export" }}
  </Button>
  <Menu ref="menu" :model="items" popup data-testid="audit-export-menu" />
</template>
