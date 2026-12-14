<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from "vue";
import { useToast } from "primevue/usetoast";
import { fetchDoc, fetchPage } from "@/api/dataSource";
import type { KVPanelConfig } from "@/types/projection";
import type { PanelProps } from "../core/types";
import CodeTextEditor from "../shared/CodeTextEditor.vue";
import AppAlert from "@/components/AppAlert.vue";
import { useDirtyGuard } from "../shared/useDirtyGuard";
import { useCloseGuard } from "@/panels/core/closeGuard";
import { useConnectionInvalidationRefresh } from "../shared/useConnectionInvalidationRefresh";
import { useBlockedRoutes } from "../shared/useBlockedRoutes";
import { keyLabel, keyParams } from "./kvValue";
import type { KVDetail, KVEntry, KVRow } from "./kv/types";
import { useKVKeys } from "./kv/useKVKeys";
import { useKVTree } from "./kv/useKVTree";
import { useKVValue } from "./kv/useKVValue";
import KVCreateDialog from "./kv/KVCreateDialog.vue";
import KVMembers from "./kv/KVMembers.vue";
import type { KVMemberRoutes } from "./kv/useKVMembers";
import KVConflictDialog from "./kv/KVConflictDialog.vue";
import KVKeyNameDialog from "./kv/KVKeyNameDialog.vue";
import KVTtlDialog from "./kv/KVTtlDialog.vue";
import { useKVKeyOps } from "./kv/useKVKeyOps";
import { useKVWrites } from "./kv/useKVWrites";
import PrivilegedSaveDialog from "../shared/PrivilegedSaveDialog.vue";
import {
  isSaveCancelled,
  usePrivilegedSave,
} from "../shared/usePrivilegedSave";
import KVKeyPane from "./kv/KVKeyPane.vue";
import KVValueHeader from "./kv/KVValueHeader.vue";
import KVValueToolbar from "./kv/KVValueToolbar.vue";

// Match semantics belong to the plugin, so the panel only forwards the filter
// term as `q`.
const PAGE_SIZE = 200;

const props = defineProps<PanelProps>();
const toast = useToast();

const selected = ref<KVEntry | null>(null);
const tableSelection = ref<KVEntry | null>(null);
const filterText = ref("");
const loadingDetail = ref(false);
const createOpen = ref(false);
const createDialog = ref<InstanceType<typeof KVCreateDialog> | null>(null);
const view = ref<"list" | "tree">("list");
let detailRequest = 0;
let filterLoadHandle: ReturnType<typeof setTimeout> | undefined;
let filterPending = false;
const config = computed(() => props.config as KVPanelConfig | undefined);
const keyParam = computed(() => config.value?.keyParam ?? "key");
const configWritable = computed(() => config.value?.writable === true);
const blocked = useBlockedRoutes(() => props.connectionId);
// A read-only connection refuses every write; the panel says so once and
// disables the controls rather than letting each click fail.
const readOnlyConnection = computed(() =>
  configWritable.value
    ? (blocked.reason(config.value?.writeRouteId) ??
      blocked.reason(config.value?.createRouteId) ??
      "")
    : "",
);
const privilegedSave = usePrivilegedSave(props);
// Writes wait for the projection: until it is known, whether one needs the
// typed name is not.
const writable = computed(
  () =>
    configWritable.value &&
    !readOnlyConnection.value &&
    privilegedSave.ready.value,
);
const canCreate = computed(
  () => writable.value && blocked.allowed(config.value?.createRouteId),
);
const canDelete = computed(
  () => writable.value && blocked.allowed(config.value?.deleteRouteId),
);
const delimiter = computed(() => config.value?.delimiter ?? "");
const filterActive = computed(() => filterText.value.trim() !== "");
const typeOptions = computed(() =>
  (config.value?.valueTypes ?? []).map((value) => ({ label: value, value })),
);
const hasTypes = computed(() => typeOptions.value.length > 0);
const COLLECTION_TYPES = new Set(["hash", "set", "zset", "list"]);
const valueView = ref<"members" | "raw">("raw");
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
      undefined,
      // A failed scan shows in place; a failed "load more" has its own toast.
      { inlineErrors: true },
    );
  },
  onAdded: (added) => tree.insert(added),
  onReset: () => tree.reset(),
  onRemoved: () => tree.rebuild(),
});
const { entries } = keys;
const loading = keys.loading;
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
  if (isSaveCancelled(e)) return;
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
  canRefresh: () => !dirty.value && !writes.saving.value && !createOpen.value,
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

async function selectRow(entry: KVEntry): Promise<void> {
  if (entry.key === selected.value?.key) {
    tableSelection.value = selected.value;
    return;
  }
  const selectedChanged = await guardedLoadDetail(entry);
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

const keyOps = useKVKeyOps({
  connectionId: () => props.connectionId,
  config,
  ctx: resolveCtx,
  keyParam,
  selected,
  blocked: blocked.reason,
  writable,
  guard: privilegedSave.guard,
});

const writes = useKVWrites({
  connectionId: () => props.connectionId,
  config,
  keyParam,
  ctx: resolveCtx,
  selected,
  keys,
  value,
  keyOps,
  loadDetail,
  activate: activateEntry,
  notifyError,
  privileged: privilegedSave,
  afterCreate: () => {
    createOpen.value = false;
    createDialog.value?.reset();
  },
});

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
    <KVKeyPane
      v-model:filter="filterText"
      v-model:view="view"
      v-model:table-selection="tableSelection"
      :keys="keys"
      :tree="tree"
      :selected="selected"
      :exact-key="exactKey"
      :filter-active="filterActive"
      :can-show-create="configWritable && Boolean(config?.createRouteId)"
      :can-create="canCreate"
      :read-only-reason="readOnlyConnection"
      :busy="writes.saving.value"
      @refresh="guardedLoad"
      @create="createOpen = true"
      @open-exact="openExactKey"
      @activate="activateRow"
      @row-select="selectRow"
      @row-unselect="restoreSelection"
      @load-more="loadMore"
    />

    <div class="flex min-h-0 min-w-0 flex-col">
      <KVValueHeader
        :config="config"
        :selected="selected"
        :detail="detail"
        :key-ops="keyOps"
        :can-write="configWritable"
        :writable="writable"
        :can-delete="canDelete"
        :read-only-connection="readOnlyConnection"
        :read-only-reason="readOnlyReason"
        :shows-members="showsMembers"
        :dirty="dirty"
        :busy="writes.saving.value"
        :loading-detail="loadingDetail"
        @save="writes.save()"
        @delete="writes.confirmRemove"
        @rename="confirmBeforeDiscard(() => keyOps.openName('rename'))"
        @expiry="keyOps.ttlOpen.value = true"
      />

      <div v-if="!selected" class="p-6 text-sm text-muted-color">
        Select a key to inspect its value.
      </div>
      <div v-else class="flex min-h-0 flex-1 flex-col gap-3 p-4">
        <KVValueToolbar
          v-model:type="type"
          v-model:value-view="valueView"
          :detail="detail"
          :type-options="typeOptions"
          :pick-type="hasTypes && editable && !showsMembers"
          :can-switch-view="
            Boolean(
              memberRoutes && detail && COLLECTION_TYPES.has(detail.type ?? ''),
            )
          "
        />
        <KVMembers
          v-if="showsMembers && memberRoutes && selectedKeyParams"
          :connection-id="connectionId"
          :ctx="resolveCtx"
          :routes="memberRoutes"
          :key-params="selectedKeyParams"
          :type="detail?.type ?? ''"
          :writable="writable"
          :guard="privilegedSave.guard"
          @changed="onMembersChanged"
        />
        <template v-else>
          <AppAlert v-if="readOnlyConnection" tone="info">
            {{ readOnlyConnection }}
          </AppAlert>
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
      :saving="writes.saving.value"
      @create="writes.create"
    />
    <KVTtlDialog
      v-model:visible="keyOps.ttlOpen.value"
      :key-name="selected ? keyLabel(selected) : ''"
      :ttl="detail?.ttl"
      :busy="keyOps.busy.value"
      @submit="writes.applyExpiry"
    />
    <KVKeyNameDialog
      v-model:visible="keyOps.nameOpen.value"
      :mode="keyOps.nameMode.value"
      :current="selected?.key ?? ''"
      :busy="keyOps.busy.value"
      @submit="writes.applyName"
    />
    <KVConflictDialog
      v-model:visible="writes.conflictOpen.value"
      :key-name="selected ? keyLabel(selected) : ''"
      :busy="writes.saving.value"
      @reload="writes.reloadAfterConflict"
      @overwrite="writes.save(true)"
    />
    <PrivilegedSaveDialog
      :save="privilegedSave"
      :connection-id="connectionId"
      :resource="resource"
      :record="record"
    />
  </div>
</template>
