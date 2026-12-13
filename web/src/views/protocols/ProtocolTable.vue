<script setup lang="ts">
import DataTable from "primevue/datatable";
import Column from "primevue/column";
import { computed, useTemplateRef } from "vue";
import { useElementSize } from "@vueuse/core";
import Tag from "primevue/tag";
import AppIcon from "@/components/AppIcon.vue";
import AvailabilitySelect from "./AvailabilitySelect.vue";
import type {
  ProtocolAdminItem,
  ProtocolAvailability,
} from "@/types/projection";

const props = defineProps<{
  protocols: ProtocolAdminItem[];
  loading: boolean;
  saving: Record<string, boolean>;
  // showStatus adds the subprocess health column for installed plugins.
  showStatus?: boolean;
  emptyText: string;
}>();

const emit = defineEmits<{
  (
    e: "set-availability",
    item: ProtocolAdminItem,
    next: ProtocolAvailability,
  ): void;
}>();

// Below this width the availability control moves under the capabilities, so
// the only action never starts off-screen behind a sideways scroll.
const STACK_BELOW_PX = 672;
const root = useTemplateRef<HTMLElement>("root");
const { width } = useElementSize(root);
const stacked = computed(() => width.value > 0 && width.value < STACK_BELOW_PX);

function transportLabel(p: ProtocolAdminItem): string {
  if (!p.transports?.length) return "—";
  return p.transports
    .map((t) => (t === "agent" ? "Agent" : "Direct"))
    .join(", ");
}

// Shown under the protocol name when its own column is folded away.
function secondaryLabel(p: ProtocolAdminItem): string {
  return props.showStatus ? p.version || "—" : transportLabel(p);
}

const wideOnly = {
  headerCell: "hidden @3xl:table-cell",
  bodyCell: "hidden @3xl:table-cell",
};

function labelize(value: string): string {
  return value.replace(/[_-]+/g, " ");
}

const maxCapabilities = 3;
function capabilitySummary(p: ProtocolAdminItem): {
  shown: string[];
  hidden: string[];
} {
  const caps = p.capabilities ?? [];
  return {
    shown: caps.slice(0, maxCapabilities),
    hidden: caps.slice(maxCapabilities),
  };
}

type RiskSeverity = "success" | "info" | "warn" | "danger";
const riskOrder = ["safe", "write", "destructive", "privileged"] as const;
const riskMeta: Record<string, { label: string; severity: RiskSeverity }> = {
  safe: { label: "Safe", severity: "success" },
  write: { label: "Write", severity: "info" },
  destructive: { label: "Destructive", severity: "warn" },
  privileged: { label: "Privileged", severity: "danger" },
};

function riskBadge(
  p: ProtocolAdminItem,
): { label: string; severity: RiskSeverity; title: string } | null {
  const risks = p.risks ?? [];
  const present = riskOrder.filter((level) => risks.includes(level));
  const top = present.at(-1);
  if (!top) return null;
  return {
    ...riskMeta[top],
    title: `Highest risk of any action. This protocol has actions rated: ${present
      .map((level) => riskMeta[level].label)
      .join(", ")}.`,
  };
}
</script>

<template>
  <!-- A container so narrow widths fold secondary columns into the protocol
       cell instead of scrolling sideways. -->
  <div ref="root" class="@container h-full">
    <DataTable
      :value="props.protocols"
      :loading="props.loading"
      scrollable
      scroll-height="flex"
    >
      <Column header="Protocol">
        <template #body="{ data }">
          <span class="flex items-center gap-2">
            <AppIcon :icon="(data as ProtocolAdminItem).icon" :size="18" />
            <span class="min-w-0">
              <span class="flex flex-wrap items-center gap-x-2 gap-y-1">
                <span
                  class="font-medium text-surface-800 dark:text-surface-100"
                  >{{ (data as ProtocolAdminItem).title }}</span
                >
                <Tag
                  v-if="riskBadge(data as ProtocolAdminItem)"
                  class="@3xl:hidden"
                  :value="riskBadge(data as ProtocolAdminItem)!.label"
                  :severity="riskBadge(data as ProtocolAdminItem)!.severity"
                  :title="riskBadge(data as ProtocolAdminItem)!.title"
                />
              </span>
              <span class="block text-xs text-muted-color"
                >{{ (data as ProtocolAdminItem).name
                }}<span class="@3xl:hidden">
                  · {{ secondaryLabel(data as ProtocolAdminItem) }}</span
                ></span
              >
            </span>
          </span>
        </template>
      </Column>
      <Column
        v-if="props.showStatus"
        field="version"
        header="Version"
        :pt="wideOnly"
        :pt-options="{ mergeProps: true }"
      >
        <template #body="{ data }">
          <span class="text-sm text-muted-color">{{
            (data as ProtocolAdminItem).version || "—"
          }}</span>
        </template>
      </Column>
      <Column v-if="props.showStatus" header="Status">
        <template #body="{ data }">
          <span
            class="inline-flex items-center gap-1.5 text-sm"
            :class="
              (data as ProtocolAdminItem).healthy
                ? 'text-emerald-700 dark:text-emerald-400'
                : 'text-rose-700 dark:text-rose-400'
            "
          >
            <span
              class="h-2 w-2 rounded-full"
              :class="
                (data as ProtocolAdminItem).healthy
                  ? 'bg-emerald-500'
                  : 'bg-rose-500'
              "
            />
            {{ (data as ProtocolAdminItem).healthy ? "Running" : "Offline" }}
          </span>
        </template>
      </Column>
      <Column
        v-if="!props.showStatus"
        header="Transports"
        :pt="wideOnly"
        :pt-options="{ mergeProps: true }"
      >
        <template #body="{ data }">
          <span class="text-sm text-muted-color">{{
            transportLabel(data as ProtocolAdminItem)
          }}</span>
        </template>
      </Column>
      <Column
        :header="stacked ? 'Capabilities and availability' : 'Capabilities'"
      >
        <template #body="{ data }">
          <div class="flex max-w-56 flex-wrap items-center gap-1">
            <span
              v-for="cap in capabilitySummary(data as ProtocolAdminItem).shown"
              :key="cap"
              class="rounded bg-surface-100 px-1.5 py-0.5 text-xs text-surface-600 capitalize dark:bg-surface-800 dark:text-surface-300"
              >{{ labelize(cap) }}</span
            >
            <span
              v-if="capabilitySummary(data as ProtocolAdminItem).hidden.length"
              class="rounded bg-surface-100 px-1.5 py-0.5 text-xs text-surface-600 dark:bg-surface-800 dark:text-surface-400"
              :title="
                capabilitySummary(data as ProtocolAdminItem)
                  .hidden.map(labelize)
                  .join(', ')
              "
              >+{{
                capabilitySummary(data as ProtocolAdminItem).hidden.length
              }}</span
            >
            <span
              v-if="(data as ProtocolAdminItem).recording?.length"
              class="inline-flex items-center gap-1 rounded bg-surface-100 px-1.5 py-0.5 text-xs text-surface-600 dark:bg-surface-800 dark:text-surface-400"
              :title="`Sessions can be recorded (${(data as ProtocolAdminItem).recording!.map(labelize).join(', ')})`"
            >
              <AppIcon :icon="{ type: 'lucide', value: 'video' }" :size="12" />
              Recording
            </span>
            <span
              v-if="
                !(data as ProtocolAdminItem).capabilities?.length &&
                !(data as ProtocolAdminItem).recording?.length
              "
              class="text-sm text-muted-color"
              >—</span
            >
          </div>
          <AvailabilitySelect
            v-if="stacked"
            class="mt-2 max-w-44"
            :protocol="data as ProtocolAdminItem"
            :saving="!!props.saving[(data as ProtocolAdminItem).name]"
            @change="
              emit('set-availability', data as ProtocolAdminItem, $event)
            "
          />
        </template>
      </Column>
      <Column header="Risk" :pt="wideOnly" :pt-options="{ mergeProps: true }">
        <template #body="{ data }">
          <Tag
            v-if="riskBadge(data as ProtocolAdminItem)"
            :value="riskBadge(data as ProtocolAdminItem)!.label"
            :severity="riskBadge(data as ProtocolAdminItem)!.severity"
            :title="riskBadge(data as ProtocolAdminItem)!.title"
          />
          <span v-else class="text-sm text-muted-color">—</span>
        </template>
      </Column>
      <Column
        v-if="!stacked"
        header="Availability"
        :pt="{ bodyCell: 'w-36 @3xl:w-44' }"
        :pt-options="{ mergeProps: true }"
      >
        <template #body="{ data }">
          <AvailabilitySelect
            :protocol="data as ProtocolAdminItem"
            :saving="!!props.saving[(data as ProtocolAdminItem).name]"
            @change="
              emit('set-availability', data as ProtocolAdminItem, $event)
            "
          />
        </template>
      </Column>
      <template #empty>{{ props.emptyText }}</template>
    </DataTable>
  </div>
</template>
