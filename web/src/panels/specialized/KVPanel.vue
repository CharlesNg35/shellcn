<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from "vue";
import DataTable from "primevue/datatable";
import Column from "primevue/column";
import Button from "primevue/button";
import InputText from "primevue/inputtext";
import Select from "primevue/select";
import SelectButton from "primevue/selectbutton";
import Badge from "primevue/badge";
import Tag from "primevue/tag";
import { useToast } from "primevue/usetoast";
import { fetchDoc, fetchPage, runFormAction } from "@/api/dataSource";
import type { KVPanelConfig } from "@/types/projection";
import type { PanelProps } from "../core/types";
import CodeTextEditor from "../shared/CodeTextEditor.vue";
import PanelError from "../shared/PanelError.vue";
import SkeletonList from "@/components/SkeletonList.vue";
import AppIcon from "@/components/AppIcon.vue";
import AppAlert from "@/components/AppAlert.vue";
import { useDirtyGuard } from "../shared/useDirtyGuard";
import { useCloseGuard } from "@/panels/core/closeGuard";
import { useConnectionInvalidationRefresh } from "../shared/useConnectionInvalidationRefresh";
import { useConfirmAction } from "@/composables/useConfirmAction";
import { keyLabel, keyParams, structuredValueError } from "./kvValue";
import type { KVDetail, KVEntry, KVNewKey, KVRow } from "./kv/types";
import { useKVKeys } from "./kv/useKVKeys";
import { useKVTree } from "./kv/useKVTree";
import { useKVValue } from "./kv/useKVValue";
import KVKeyTree from "./kv/KVKeyTree.vue";
import KVCreateDialog from "./kv/KVCreateDialog.vue";
import KVMembers from "./kv/KVMembers.vue";
import type { KVMemberRoutes } from "./kv/useKVMembers";

interface RowSelectEvent {
  data: KVEntry;
}

// Match semantics belong to the plugin, so the panel only forwards the filter
// term as `q`.
const PAGE_SIZE = 200;
const VIRTUAL_THRESHOLD = 200;
const TABLE_ROW_HEIGHT = 37;

const props = defineProps<PanelProps>();
const toast = useToast();
const { confirmDanger } = useConfirmAction();

const selected = ref<KVEntry | null>(null);
const tableSelection = ref<KVEntry | null>(null);
const filterText = ref("");
const loadingDetail = ref(false);
const saving = ref(false);
const createOpen = ref(false);
const createDialog = ref<InstanceType<typeof KVCreateDialog> | null>(null);
const view = ref<"list" | "tree">("list");
let detailRequest = 0;
let filterLoadHandle: ReturnType<typeof setTimeout> | undefined;
let filterPending = false;
const config = computed(() => props.config as KVPanelConfig | undefined);
const keyParam = computed(() => config.value?.keyParam ?? "key");
const writable = computed(() => config.value?.writable === true);
const delimiter = computed(() => config.value?.delimiter ?? "");
const filterActive = computed(() => filterText.value.trim() !== "");
const viewOptions = [
  { value: "list", icon: { type: "lucide" as const, value: "list" } },
  { value: "tree", icon: { type: "lucide" as const, value: "folder-tree" } },
];
const typeOptions = computed(() =>
  (config.value?.valueTypes ?? []).map((value) => ({ label: value, value })),
);
const hasTypes = computed(() => typeOptions.value.length > 0);
const COLLECTION_TYPES = new Set(["hash", "set", "zset", "list"]);
const valueView = ref<"members" | "raw">("raw");
const valueViewOptions = [
  {
    label: "Members",
    value: "members",
    icon: { type: "lucide" as const, value: "table-2" },
  },
  {
    label: "Raw",
    value: "raw",
    icon: { type: "lucide" as const, value: "braces" },
  },
];
const memberRoutes = computed<KVMemberRoutes | null>(() =>
  config.value?.membersRouteId
    ? {
        list: config.value.membersRouteId,
        write: config.value.memberWriteRouteId,
        remove: config.value.memberDeleteRouteId,
      }
    : null,
);
const showsMembers = computed(
  () =>
    !!memberRoutes.value &&
    !!detail.value &&
    COLLECTION_TYPES.has(detail.value.type ?? "") &&
    valueView.value === "members",
);
const selectedKeyParams = computed(() =>
  selected.value ? keyParams(keyParam.value, selected.value) : null,
);
// Scanning a huge keyspace for one key can take many pages; a typed name can
// be read directly instead.
const exactKey = computed(() => {
  const name = filterText.value.trim();
  if (!name || !config.value?.readRouteId || /[*?[\]\\]/.test(name)) return "";
  return entries.value.some((e) => e.key === name) ? "" : name;
});

function openExactKey(): void {
  if (exactKey.value) void guardedLoadDetail({ key: exactKey.value });
}

const resolveCtx = computed(() => ({
  resource: props.resource,
  record: props.record,
}));

const keys = useKVKeys({
  fetchPage: (from) => {
    const search = filterText.value.trim();
    return fetchPage<KVEntry>(
      props.connectionId,
      props.source!,
      { resource: props.resource, record: props.record },
      {
        filter: search ? { q: search } : undefined,
        cursor: from,
        limit: PAGE_SIZE,
      },
    );
  },
  onAdded: (added) => tree.insert(added),
  onReset: () => tree.reset(),
  onRemoved: () => tree.rebuild(),
});
const { entries, error, hasMore, capped, canLoadMore, countLabel } = keys;
const loading = keys.loading;
const loadingMore = keys.loadingMore;
const tree = useKVTree({ entries, delimiter, filterActive });
const hasTree = tree.hasTree;
const value = useKVValue({ writable, selected });
const {
  detail,
  editor,
  type,
  valueError,
  readOnlyReason,
  editable,
  editorLanguage,
  dirty,
} = value;
const tableVirtualScroller = computed(() =>
  entries.value.length > VIRTUAL_THRESHOLD
    ? { itemSize: TABLE_ROW_HEIGHT }
    : undefined,
);

const { confirmBeforeDiscard } = useDirtyGuard({
  isDirty: () => dirty.value,
  header: "Discard unsaved key changes?",
  message: "This key has unsaved changes. Discard them and continue?",
});
useCloseGuard(() => dirty.value);

function activateEntry(entry: KVEntry | null): void {
  selected.value = entry;
  tableSelection.value = entry;
  if (entry) tree.reveal(entry);
}

function notifyError(summary: string, e: unknown): void {
  toast.add({
    severity: "error",
    summary,
    detail: e instanceof Error ? e.message : String(e),
    life: 4000,
  });
}

// How a key list reload treats the value open in the editor: "reload" reads it
// again, "keepEdits" does unless it was edited while the list loaded, and
// "keep" leaves it alone while its key is still listed.
type OpenValue = "reload" | "keepEdits" | "keep";

async function load(open: OpenValue = "reload"): Promise<void> {
  if (!props.source) {
    loading.value = false;
    return;
  }
  filterPending = false;
  await keys.load(async () => {
    if (open !== "reload" && dirty.value) return;
    const current = selected.value;
    const listed = current
      ? entries.value.find((entry) => entry.key === current.key)
      : undefined;
    if (listed && open === "keep") {
      activateEntry(listed);
      return;
    }
    activateEntry(listed ?? entries.value[0] ?? null);
    if (selected.value) await loadDetail(selected.value);
  });
}

function loadMore(): Promise<void> {
  if (!props.source) return Promise.resolve();
  return keys.loadMore((e) => notifyError("Could not load more keys", e));
}

useConnectionInvalidationRefresh({
  connectionId: () => props.connectionId,
  refresh: () => load("keepEdits"),
  canRefresh: () => !dirty.value && !saving.value && !createOpen.value,
});

async function loadDetail(entry: KVEntry): Promise<void> {
  const request = ++detailRequest;
  activateEntry(entry);
  value.show(null);
  type.value = entry.type ?? "string";
  const routeId = config.value?.readRouteId;
  if (!routeId) {
    value.show(entry);
    return;
  }
  loadingDetail.value = true;
  try {
    const loaded = await fetchDoc<KVDetail>(
      props.connectionId,
      { routeId, params: keyParams(keyParam.value, entry) },
      { resource: props.resource, record: props.record },
    );
    if (request !== detailRequest) return;
    value.show(loaded);
    type.value = loaded.type ?? entry.type ?? "string";
    // A value too large to edit whole opens on its members.
    valueView.value = loaded.truncated ? "members" : "raw";
  } catch (e) {
    if (request !== detailRequest) return;
    value.show(null);
    notifyError("Could not load key", e);
  } finally {
    if (request === detailRequest) loadingDetail.value = false;
  }
}

async function guardedLoad(): Promise<void> {
  await confirmBeforeDiscard(() => load());
}

// A new filter is a new scan: paging restarts from the server with the pattern
// pushed down, instead of narrowing what happens to be in memory. Unsaved edits
// hold the reload back rather than cancel it, so the filter is honoured as soon
// as the editor is clean again.
function queueFilterLoad(): void {
  if (filterLoadHandle) clearTimeout(filterLoadHandle);
  filterLoadHandle = setTimeout(() => {
    filterLoadHandle = undefined;
    filterPending = dirty.value;
    if (!filterPending) void load("keep");
  }, 250);
}

async function guardedLoadDetail(entry: KVEntry): Promise<boolean> {
  return confirmBeforeDiscard(() => loadDetail(entry));
}

async function selectRow(event: RowSelectEvent): Promise<void> {
  if (event.data.key === selected.value?.key) {
    tableSelection.value = selected.value;
    return;
  }
  const selectedChanged = await guardedLoadDetail(event.data);
  if (!selectedChanged) {
    tableSelection.value = selected.value;
  }
}

async function activateRow(row: KVRow): Promise<void> {
  if (row.entry) {
    await guardedLoadDetail(row.entry);
    return;
  }
  tree.toggle(row);
}

// The raw view is read again after member edits so it never shows stale data;
// an unsaved raw draft is only replaced once the user agrees.
let membersChanged = false;
function onMembersChanged(): void {
  membersChanged = true;
}
watch(valueView, (next) => {
  const entry = selected.value;
  if (next !== "raw" || !membersChanged || !entry) return;
  void confirmBeforeDiscard(() => {
    membersChanged = false;
    return loadDetail(entry);
  });
});

function restoreSelection(): void {
  tableSelection.value = selected.value;
}

async function save(): Promise<void> {
  const entry = selected.value;
  if (!entry || !editable.value || !config.value?.writeRouteId) return;
  valueError.value = structuredValueError(type.value, editor.value);
  if (valueError.value) return;
  saving.value = true;
  try {
    await runFormAction(
      props.connectionId,
      config.value.writeRouteId,
      { resource: props.resource, record: props.record },
      { key: entry.key, type: type.value, value: editor.value },
      keyParams(keyParam.value, entry),
      "PUT",
    );
    toast.add({ severity: "success", summary: "Key saved", life: 2200 });
    keys.upsert({ ...entry, type: type.value });
    await loadDetail(keys.find(entry.key) ?? entry);
  } catch (e) {
    notifyError("Save failed", e);
  } finally {
    saving.value = false;
  }
}

async function createKey(created: KVNewKey): Promise<void> {
  if (!config.value?.createRouteId) return;
  const invalid = structuredValueError(created.type, created.value);
  if (invalid) {
    notifyError("Create failed", invalid);
    return;
  }
  saving.value = true;
  try {
    await runFormAction(
      props.connectionId,
      config.value.createRouteId,
      { resource: props.resource, record: props.record },
      { key: created.key, type: created.type, value: created.value },
      { [keyParam.value]: created.key },
      "PUT",
    );
    toast.add({ severity: "success", summary: "Key created", life: 2200 });
    createOpen.value = false;
    createDialog.value?.reset();
    const entry: KVEntry = { key: created.key, type: created.type };
    keys.upsert(entry);
    await loadDetail(keys.find(created.key) ?? entry);
  } catch (e) {
    notifyError("Create failed", e);
  } finally {
    saving.value = false;
  }
}

function confirmRemove(): void {
  const entry = selected.value;
  if (!entry || !config.value?.deleteRouteId) return;
  confirmDanger({
    header: "Delete key?",
    message: `Delete "${keyLabel(entry)}"? This cannot be undone.`,
    accept: () => remove(entry),
  });
}

async function remove(entry: KVEntry): Promise<void> {
  if (!config.value?.deleteRouteId) return;
  saving.value = true;
  try {
    await runFormAction(
      props.connectionId,
      config.value.deleteRouteId,
      { resource: props.resource, record: props.record },
      {},
      keyParams(keyParam.value, entry),
      "DELETE",
    );
    toast.add({ severity: "success", summary: "Key deleted", life: 2200 });
    const next = keys.remove(entry.key);
    value.show(null);
    activateEntry(null);
    if (next) await loadDetail(next);
  } catch (e) {
    notifyError("Delete failed", e);
  } finally {
    saving.value = false;
  }
}

watch(hasTree, (has) => (view.value = has ? "tree" : "list"), {
  immediate: true,
});

watch(
  () => [props.connectionId, props.resource?.uid],
  () => load(),
  {
    immediate: true,
  },
);

watch(filterText, queueFilterLoad);

// A filter reload skipped because of unsaved edits runs as soon as they resolve.
watch(dirty, (isDirty) => {
  if (isDirty || !filterPending) return;
  filterPending = false;
  void load("keep");
});

onUnmounted(() => {
  if (filterLoadHandle) clearTimeout(filterLoadHandle);
});
</script>

<template>
  <div
    class="grid h-full min-h-0 w-full grid-cols-[minmax(12rem,min(22rem,40%))_minmax(0,1fr)] overflow-hidden"
  >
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
          class="min-w-0 flex-1 basis-40"
        />
        <SelectButton
          v-if="hasTree"
          v-model="view"
          :options="viewOptions"
          option-value="value"
          :allow-empty="false"
          aria-label="Key view"
          class="shrink-0"
        >
          <template #option="{ option }">
            <AppIcon :icon="option.icon" :size="14" />
          </template>
        </SelectButton>
        <Button
          type="button"
          severity="secondary"
          class="shrink-0"
          :disabled="loading"
          @click="guardedLoad"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'refresh-cw' }"
            :size="14"
            :loading="loading"
          />
          Refresh
        </Button>
        <Button
          v-if="writable && config?.createRouteId"
          type="button"
          label="New"
          class="shrink-0"
          :disabled="saving"
          @click="createOpen = true"
        />
      </div>

      <div
        v-if="exactKey && !loading"
        class="border-b border-surface-200 px-3 py-1.5 dark:border-surface-800"
      >
        <Button
          type="button"
          text
          size="small"
          class="max-w-full"
          :aria-label="`Open key ${exactKey}`"
          @click="openExactKey"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'key-round' }" :size="14" />
          <span class="truncate">Open “{{ exactKey }}”</span>
        </Button>
      </div>

      <PanelError
        v-if="error && !entries.length"
        :message="error"
        retryable
        @retry="guardedLoad"
      />
      <SkeletonList v-else-if="loading && !entries.length" :rows="8" />
      <template v-else>
        <PanelError
          v-if="error"
          class="border-b border-surface-200 dark:border-surface-800"
          :message="error"
          retryable
          @retry="guardedLoad"
        />
        <div
          v-if="!entries.length"
          class="min-h-0 flex-1 px-4 py-8 text-center text-sm text-surface-400"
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
          @activate="activateRow"
        />

        <DataTable
          v-else
          v-model:selection="tableSelection"
          :value="entries"
          data-key="key"
          scrollable
          scroll-height="flex"
          selection-mode="single"
          class="min-h-0 flex-1"
          :virtual-scroller-options="tableVirtualScroller"
          @row-select="selectRow"
          @row-unselect="restoreSelection"
        >
          <Column field="key" header="Key">
            <template #body="{ data }">{{ keyLabel(data) }}</template>
          </Column>
          <Column field="type" header="Type" style="width: 6rem" />
          <template #empty>No keys.</template>
        </DataTable>

        <div
          v-if="entries.length || hasMore"
          class="flex flex-wrap items-center gap-x-3 gap-y-1 border-t border-surface-200 px-3 py-1.5 text-xs text-surface-400 dark:border-surface-800"
        >
          <span class="tabular-nums">{{ countLabel }}</span>
          <span v-if="capped && hasMore" class="min-w-0 truncate"
            >scanning paused — filter to narrow</span
          >
          <Button
            v-else-if="canLoadMore"
            type="button"
            text
            size="small"
            class="ml-auto"
            :label="loadingMore ? 'Loading…' : 'Load more'"
            :disabled="loadingMore || loading"
            @click="loadMore"
          />
        </div>
      </template>
    </div>

    <div class="flex min-h-0 min-w-0 flex-col">
      <div
        class="flex flex-wrap items-center justify-between gap-3 border-b border-surface-200 px-4 py-3 dark:border-surface-800"
      >
        <div class="min-w-0 flex-1">
          <p class="truncate font-medium text-surface-900 dark:text-surface-0">
            {{ selected ? keyLabel(selected) : "No key selected" }}
          </p>
          <p v-if="selected && detail" class="text-xs text-surface-400">
            {{ detail.type || "string" }}
            <span v-if="detail.ttl != null"> · TTL {{ detail.ttl }}</span>
          </p>
        </div>
        <div
          v-if="writable && selected"
          class="flex shrink-0 items-center gap-2"
        >
          <Badge
            v-if="dirty"
            value="Unsaved"
            severity="warn"
            aria-live="polite"
          />
          <Button
            v-if="config?.deleteRouteId"
            type="button"
            label="Delete"
            severity="danger"
            outlined
            :disabled="saving"
            @click="confirmRemove"
          />
          <Button
            v-if="config?.writeRouteId && !readOnlyReason && !showsMembers"
            type="button"
            label="Save"
            :loading="saving"
            :disabled="saving || loadingDetail || !detail || !dirty"
            @click="save"
          />
        </div>
      </div>

      <div v-if="!selected" class="p-6 text-sm text-surface-400">
        Select a key to inspect its value.
      </div>
      <div v-else class="flex min-h-0 flex-1 flex-col gap-3 p-4">
        <div class="flex flex-wrap items-end gap-3">
          <div v-if="hasTypes && editable && !showsMembers" class="w-40">
            <label class="mb-1 block text-xs text-surface-400">Type</label>
            <Select
              v-model="type"
              :options="typeOptions"
              option-label="label"
              option-value="value"
              aria-label="Type"
            />
          </div>
          <Tag
            v-else-if="detail"
            :value="detail.type || 'string'"
            severity="secondary"
            aria-label="Type"
          />
          <SelectButton
            v-if="
              memberRoutes && detail && COLLECTION_TYPES.has(detail.type ?? '')
            "
            v-model="valueView"
            :options="valueViewOptions"
            option-label="label"
            option-value="value"
            :allow-empty="false"
            aria-label="Value view"
            size="small"
          >
            <template #option="{ option }">
              <AppIcon :icon="option.icon" :size="14" :title="option.label" />
              <span class="sr-only">{{ option.label }}</span>
            </template>
          </SelectButton>
        </div>
        <KVMembers
          v-if="showsMembers && memberRoutes && selectedKeyParams"
          :connection-id="connectionId"
          :ctx="resolveCtx"
          :routes="memberRoutes"
          :key-params="selectedKeyParams"
          :type="detail?.type ?? ''"
          :writable="writable"
          @changed="onMembersChanged"
        />
        <template v-else>
          <AppAlert v-if="readOnlyReason" tone="warning">
            {{ readOnlyReason }}
          </AppAlert>
          <AppAlert v-if="valueError" tone="danger">{{ valueError }}</AppAlert>
          <CodeTextEditor
            v-model:value="editor"
            class="min-h-0 flex-1"
            :language="editorLanguage"
            :readonly="!editable"
            :disabled="loadingDetail"
            aria-label="Key value"
          />
        </template>
      </div>
    </div>

    <KVCreateDialog
      ref="createDialog"
      v-model:visible="createOpen"
      :type-options="typeOptions"
      :saving="saving"
      @create="createKey"
    />
  </div>
</template>
