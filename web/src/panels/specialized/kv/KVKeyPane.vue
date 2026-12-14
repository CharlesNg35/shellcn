<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import Column from "primevue/column";
import DataTable from "primevue/datatable";
import InputText from "primevue/inputtext";
import SelectButton from "primevue/selectbutton";
import AppIcon from "@/components/AppIcon.vue";
import SkeletonList from "@/components/SkeletonList.vue";
import { naturalCompare } from "@/lib/naturalCompare";
import PanelError from "../../shared/PanelError.vue";
import { keyLabel } from "../kvValue";
import KVKeyTree from "./KVKeyTree.vue";
import type { KVEntry, KVRow } from "./types";
import type { useKVKeys } from "./useKVKeys";
import type { useKVTree } from "./useKVTree";

const VIRTUAL_THRESHOLD = 200;
const TABLE_ROW_HEIGHT = 37;

const props = defineProps<{
  keys: ReturnType<typeof useKVKeys>;
  tree: ReturnType<typeof useKVTree>;
  selected: KVEntry | null;
  exactKey: string;
  filterActive: boolean;
  canShowCreate: boolean;
  canCreate: boolean;
  readOnlyReason: string;
  busy: boolean;
}>();
const filterText = defineModel<string>("filter", { required: true });
const view = defineModel<"list" | "tree">("view", { required: true });
const tableSelection = defineModel<KVEntry | null>("tableSelection", {
  required: true,
});
const emit = defineEmits<{
  refresh: [];
  create: [];
  "open-exact": [];
  activate: [row: KVRow];
  "row-select": [entry: KVEntry];
  "row-unselect": [];
  "load-more": [];
}>();

const hasTree = computed(() => props.tree.hasTree.value);
const viewOptions = [
  {
    value: "list",
    label: "List view",
    icon: { type: "lucide" as const, value: "list" },
  },
  {
    value: "tree",
    label: "Tree view",
    icon: { type: "lucide" as const, value: "folder-tree" },
  },
];
// Pages arrive in scan order; the list reads in natural key order.
const listEntries = computed(() =>
  [...props.keys.entries.value].sort((a, b) => naturalCompare(a.key, b.key)),
);
const tableVirtualScroller = computed(() =>
  props.keys.entries.value.length > VIRTUAL_THRESHOLD
    ? { itemSize: TABLE_ROW_HEIGHT }
    : undefined,
);
</script>

<template>
  <div
    class="flex min-h-0 min-w-0 flex-col border-r border-surface-200 dark:border-surface-800"
  >
    <div
      class="flex flex-wrap items-center gap-2 border-b border-surface-200 p-3 dark:border-surface-800"
    >
      <InputText
        v-model="filterText"
        placeholder="Filter keys…"
        aria-label="Filter keys"
        class="min-w-0 flex-1 basis-24"
      />
      <SelectButton
        v-if="hasTree"
        v-model="view"
        :options="viewOptions"
        option-label="label"
        option-value="value"
        :allow-empty="false"
        aria-label="Key view"
        class="shrink-0"
      >
        <template #option="{ option }">
          <AppIcon :icon="option.icon" :size="14" :title="option.label" />
          <span class="sr-only">{{ option.label }}</span>
        </template>
      </SelectButton>
      <Button
        type="button"
        severity="secondary"
        class="shrink-0"
        aria-label="Refresh keys"
        v-tooltip.bottom="'Refresh keys'"
        :disabled="keys.loading.value"
        @click="emit('refresh')"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: 'refresh-cw' }"
          :size="14"
          :loading="keys.loading.value"
        />
      </Button>
      <Button
        v-if="canShowCreate"
        type="button"
        label="New"
        class="shrink-0"
        :title="readOnlyReason || undefined"
        :disabled="busy || !canCreate"
        @click="emit('create')"
      />
    </div>

    <div
      v-if="exactKey && !keys.loading.value"
      class="border-b border-surface-200 px-3 py-1.5 dark:border-surface-800"
    >
      <Button
        type="button"
        text
        size="small"
        class="max-w-full"
        :aria-label="`Open key ${exactKey}`"
        @click="emit('open-exact')"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'key-round' }" :size="14" />
        <span class="truncate">Open “{{ exactKey }}”</span>
      </Button>
    </div>

    <PanelError
      v-if="keys.error.value && !keys.entries.value.length"
      :message="keys.error.value ?? ''"
      retryable
      @retry="emit('refresh')"
    />
    <SkeletonList
      v-else-if="keys.loading.value && !keys.entries.value.length"
      :rows="8"
    />
    <template v-else>
      <PanelError
        v-if="keys.error.value"
        class="border-b border-surface-200 dark:border-surface-800"
        :message="keys.error.value ?? ''"
        retryable
        @retry="emit('refresh')"
      />
      <div
        v-if="!keys.entries.value.length"
        class="min-h-0 flex-1 px-4 py-8 text-center text-sm text-muted-color"
      >
        <p>No keys.</p>
        <p v-if="!filterActive" class="mt-1 text-xs">
          Large keyspaces load one page at a time — filter to narrow the scan.
        </p>
      </div>
      <KVKeyTree
        v-else-if="view === 'tree'"
        :rows="tree.rows.value"
        :selected-key="selected?.key"
        :is-expanded="tree.isExpanded"
        @activate="emit('activate', $event)"
      />

      <DataTable
        v-else
        v-model:selection="tableSelection"
        :value="listEntries"
        data-key="key"
        scrollable
        scroll-height="flex"
        selection-mode="single"
        class="min-h-0 flex-1"
        :virtual-scroller-options="tableVirtualScroller"
        @row-select="emit('row-select', $event.data)"
        @row-unselect="emit('row-unselect')"
      >
        <Column field="key" header="Key">
          <template #body="{ data }">{{ keyLabel(data) }}</template>
        </Column>
        <Column field="type" header="Type" style="width: 6rem" />
        <template #empty>No keys.</template>
      </DataTable>

      <div
        v-if="keys.entries.value.length || keys.hasMore.value"
        class="flex flex-wrap items-center gap-x-3 gap-y-1 border-t border-surface-200 px-3 py-1.5 text-xs text-muted-color dark:border-surface-800"
      >
        <span class="tabular-nums">{{ keys.countLabel.value }}</span>
        <span
          v-if="keys.capped.value && keys.hasMore.value"
          class="min-w-0 truncate"
          >scanning paused — filter to narrow</span
        >
        <Button
          v-else-if="keys.canLoadMore.value"
          type="button"
          text
          size="small"
          class="ml-auto"
          :label="keys.loadingMore.value ? 'Loading…' : 'Load more'"
          :disabled="keys.loadingMore.value || keys.loading.value"
          @click="emit('load-more')"
        />
      </div>
    </template>
  </div>
</template>
