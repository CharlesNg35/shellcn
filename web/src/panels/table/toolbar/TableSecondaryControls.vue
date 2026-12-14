<script setup lang="ts">
import { computed, nextTick, useTemplateRef } from "vue";
import Button from "primevue/button";
import Menu from "primevue/menu";
import type { MenuItem } from "primevue/menuitem";
import AppIcon from "@/components/AppIcon.vue";
import type { Row } from "@/types/projection";
import ColumnChooser from "../columns/ColumnChooser.vue";
import type { ColumnLayout } from "../columns/useColumnLayout";
import ExportMenu from "../export/ExportMenu.vue";
import type { ExportAllOptions } from "../export/useExportAll";
import type { ToolbarTier } from "./useToolbarFit";
import TableAutoRefresh from "../controls/TableAutoRefresh.vue";

const props = defineProps<{
  tier: ToolbarTier;
  layout: ColumnLayout;
  showColumns: boolean;
  density: "comfortable" | "compact";
  // A short viewport always uses compact rows, so there is nothing to toggle.
  densityLocked?: boolean;
  loading: boolean;
  exportable: boolean;
  exportName: string;
  exportColumns: string[];
  rows: Row[];
  first: number;
  total?: number;
  hasMore: boolean;
  connectionId: string;
  startExport: ExportAllOptions["start"];
  autoRefresh?: { everyMs: number; choices: number[]; paused: boolean };
}>();

const emit = defineEmits<{
  toggleDensity: [];
  refresh: [];
  toggleAutoRefresh: [];
  chooseRefreshInterval: [ms: number];
}>();

const chooser = useTemplateRef<InstanceType<typeof ColumnChooser>>("chooser");
const exporter = useTemplateRef<InstanceType<typeof ExportMenu>>("exporter");
const more = useTemplateRef<InstanceType<typeof Menu>>("more");
const moreAnchor = useTemplateRef<HTMLElement>("moreAnchor");

const iconOnly = computed(() => props.tier !== "full");
const folded = computed(() => props.tier === "more");
const densityLabel = computed(() =>
  props.density === "compact" ? "Comfortable rows" : "Compact rows",
);

const moreItems = computed<MenuItem[]>(() => [
  ...(props.showColumns
    ? [
        {
          label: "Columns…",
          icon: "columns-3",
          // The chooser opens once the menu has closed and given focus back.
          command: () => void nextTick(() => chooser.value?.open()),
        },
      ]
    : []),
  ...(props.densityLocked
    ? []
    : [
        {
          label: densityLabel.value,
          icon: props.density === "compact" ? "rows-3" : "rows-4",
          command: () => emit("toggleDensity"),
        },
      ]),
  ...(props.exportable
    ? [
        {
          label: "Export…",
          icon: "download",
          disabled: !props.rows.length,
          command: ({ originalEvent }: { originalEvent: Event }) =>
            exporter.value?.toggle(
              originalEvent,
              moreAnchor.value ?? undefined,
            ),
        },
      ]
    : []),
  ...(props.autoRefresh
    ? [
        {
          label: props.autoRefresh.paused
            ? "Resume auto-refresh"
            : "Pause auto-refresh",
          icon: props.autoRefresh.paused ? "play" : "pause",
          command: () => emit("toggleAutoRefresh"),
        },
      ]
    : []),
  {
    label: "Refresh",
    icon: "refresh-cw",
    disabled: props.loading,
    command: () => emit("refresh"),
  },
]);
</script>

<template>
  <div
    class="ml-auto flex shrink-0 items-center gap-2"
    data-test="table-secondary"
    :data-tier="tier"
  >
    <slot />
    <template v-if="!folded">
      <ColumnChooser
        v-if="showColumns"
        :layout="layout"
        :icon-only="iconOnly"
      />
      <Button
        v-if="!densityLocked"
        v-tooltip.bottom="densityLabel"
        type="button"
        size="small"
        severity="secondary"
        variant="text"
        :aria-pressed="density === 'compact'"
        :aria-label="
          density === 'compact'
            ? 'Switch to comfortable rows'
            : 'Switch to compact rows'
        "
        data-test="table-density"
        @click="emit('toggleDensity')"
      >
        <AppIcon
          :icon="{
            type: 'lucide',
            value: density === 'compact' ? 'rows-3' : 'rows-4',
          }"
          :size="14"
        />
      </Button>
    </template>
    <ExportMenu
      v-if="exportable"
      ref="exporter"
      :collapsed="folded"
      :icon-only="iconOnly"
      :name="exportName"
      :columns="exportColumns"
      :rows="rows"
      :first="first"
      :total="total"
      :has-more="hasMore"
      :connection-id="connectionId"
      :start-export="startExport"
    />
    <TableAutoRefresh
      v-if="autoRefresh && !folded"
      :every-ms="autoRefresh.everyMs"
      :choices="autoRefresh.choices"
      :paused="autoRefresh.paused"
      :icon-only="iconOnly"
      @toggle-pause="emit('toggleAutoRefresh')"
      @choose="emit('chooseRefreshInterval', $event)"
    />
    <Button
      v-if="!folded"
      v-tooltip.bottom="iconOnly ? 'Refresh' : undefined"
      type="button"
      size="small"
      :disabled="loading"
      severity="secondary"
      aria-label="Refresh"
      data-test="table-refresh"
      @click="emit('refresh')"
    >
      <AppIcon
        :icon="{ type: 'lucide', value: 'refresh-cw' }"
        :size="14"
        :loading="loading"
      />
      <span v-if="!iconOnly">Refresh</span>
    </Button>
    <span v-else ref="moreAnchor" class="relative inline-flex">
      <ColumnChooser
        v-if="showColumns"
        ref="chooser"
        :layout="layout"
        collapsed
      />
      <Button
        v-tooltip.bottom="'Table options'"
        type="button"
        size="small"
        severity="secondary"
        aria-label="Table options"
        aria-haspopup="true"
        data-test="table-more"
        @click="more?.toggle($event)"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: 'ellipsis' }"
          :size="14"
          :loading="loading"
        />
      </Button>
      <Menu ref="more" :model="moreItems" popup data-test="table-more-menu">
        <template #item="{ item, props: ip }">
          <a
            v-bind="ip.action"
            class="flex items-center gap-2 px-3 py-1.5 text-xs"
            :class="item.disabled ? 'pointer-events-none opacity-40' : ''"
          >
            <AppIcon
              :icon="{ type: 'lucide', value: String(item.icon) }"
              :size="14"
            />
            <span>{{ item.label }}</span>
          </a>
        </template>
      </Menu>
    </span>
  </div>
</template>
