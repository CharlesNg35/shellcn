<script setup lang="ts">
import { panelVariantData } from "../core/variants";
import { computed } from "vue";
import DashboardGrid from "./DashboardGrid.vue";
import { layoutKey } from "./layout/dashboardLayout";
import type { PanelEmits, PanelProps } from "../core/types";
import type { DashboardCell, DashboardPanelConfig } from "@/types/projection";

// `dashboard` panel type: a multi-panel grid usable as a detail/connection tab.
// Cells come from the manifest config; rendering is delegated to DashboardGrid.
const props = defineProps<PanelProps>();
const emit = defineEmits<PanelEmits>();

const cells = computed<DashboardCell[]>(
  () => (props.config as DashboardPanelConfig | undefined)?.cells ?? [],
);
const key = computed(() =>
  layoutKey({ kind: props.resource?.kind, firstCell: cells.value[0]?.key }),
);
const variantData = computed(() => panelVariantData(props));
</script>

<template>
  <DashboardGrid
    :connection-id="props.connectionId"
    :cells="cells"
    :layout-key="key"
    :actions="props.actions ?? []"
    :variant-data="variantData"
    :resource="props.resource"
    :record="props.record"
    @action-done="(action, result) => emit('actionDone', action, result)"
    @select="(row) => emit('select', row)"
  />
</template>
