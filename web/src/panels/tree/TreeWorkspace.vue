<script setup lang="ts">
import {
  computed,
  nextTick,
  onBeforeUnmount,
  ref,
  watch as vueWatch,
} from "vue";
import Button from "primevue/button";
import { VueDraggable } from "vue-draggable-plus";
import { watch as watchResource } from "@/api/dataSource";
import {
  MAX_TREE_SIDEBAR_WIDTH,
  MIN_TREE_SIDEBAR_WIDTH,
  useWorkspaceStore,
  type OpenView,
} from "@/stores/workspace";
import { useScopeStore } from "@/stores/scope";
import ResourceTree from "./ResourceTree.vue";
import DetailView from "../detail/DetailView.vue";
import PanelHost from "../core/PanelHost.vue";
import LiveKeepAlive from "../core/LiveKeepAlive";
import TabPinButton from "../core/TabPinButton.vue";
import AppIcon from "@/components/AppIcon.vue";
import SkeletonList from "@/components/SkeletonList.vue";
import { refetchDetailRow } from "./detailRowRefresh";
import { detailGateFields } from "./detailGateFields";
import { useConnectionInvalidationRefresh } from "../shared/useConnectionInvalidationRefresh";
import { provideViewDirty } from "@/composables/viewDirty";
import { useCloseConfirm } from "../core/closeGuard";
import { closeScope } from "@/stores/closeGuards";
import type {
  Action,
  ResourceIdentity,
  ResourceEvent,
  ResourceType,
  Row,
  TreeGroup,
} from "@/types/projection";

function refSubtitle(ref: ResourceIdentity): string {
  const location = [ref.scope, ref.namespace].filter(Boolean).join(" / ");
  return [ref.kind, location].filter(Boolean).join(" · ");
}

const props = defineProps<{
  connectionId: string;
  tree: TreeGroup[];
  resources: ResourceType[];
  actions: Action[];
}>();

const ws = useWorkspaceStore();
const scope = useScopeStore();
const view = computed(() => ws.view(props.connectionId));
const activeView = computed(() => ws.activeView(props.connectionId));
const layout = computed(() => ws.layout(props.connectionId));
const tabStrip = ref<HTMLElement | null>(null);
const workspaceRow = ref<HTMLElement | null>(null);
const sidebarShell = ref<HTMLElement | null>(null);
const scopeKey = computed(() => scope.key(props.connectionId));
const treeRefreshNonce = ref(0);
const isSidebarResizing = ref(false);
const treeRefreshKey = computed(() => {
  if (treeRefreshNonce.value === 0) {
    return scopeKey.value;
  }
  if (!scopeKey.value) {
    return String(treeRefreshNonce.value);
  }
  return `${scopeKey.value}:${treeRefreshNonce.value}`;
});

const resourceByKind = computed(() => {
  const map = new Map<string, ResourceType>();
  for (const r of props.resources) map.set(r.kind, r);
  return map;
});

function resolveGroupResource(key: string): ResourceType | undefined {
  const group = props.tree.find((g) => g.key === key);
  if (!group) return undefined;
  if (group.resourceKind) return resourceByKind.value.get(group.resourceKind);
  return props.resources.find((r) => r.list.routeId === group.source?.routeId);
}

const activeDetailResource = computed(() => {
  const v = activeView.value;
  return v?.kind === "detail" && v.ref
    ? resourceByKind.value.get(v.ref.kind)
    : undefined;
});

const activeListResource = computed(() => {
  const v = activeView.value;
  if (v?.kind !== "list") return undefined;
  if (v.resourceKind) return resourceByKind.value.get(v.resourceKind);
  return v.groupKey ? resolveGroupResource(v.groupKey) : undefined;
});

const activeListSource = computed(() => {
  const res = activeListResource.value;
  if (!res) return undefined;
  const params = activeView.value?.params;
  return params
    ? { ...res.list, params: { ...res.list.params, ...params } }
    : res.list;
});
function viewCacheKey(v: OpenView): string {
  return v.kind === "detail"
    ? `${props.connectionId}:${v.id}`
    : `${props.connectionId}:${v.id}:${scopeKey.value}`;
}
const activeListKey = computed(() =>
  activeView.value
    ? viewCacheKey(activeView.value)
    : `${props.connectionId}:list:${scopeKey.value}`,
);
const openViewKeys = computed(() => view.value.views.map(viewCacheKey));
const activeViewKey = computed(() =>
  activeView.value ? viewCacheKey(activeView.value) : null,
);
const { closeGuarded, isDirty: isViewDirty } = provideViewDirty(
  () => activeViewKey.value,
);
vueWatch(
  () => props.connectionId,
  (id, previous) => {
    if (previous) ws.setDirtyCheck(previous, null);
    ws.setDirtyCheck(id, (viewId) => {
      const v = view.value.views.find((x) => x.id === viewId);
      return v ? isViewDirty(viewCacheKey(v)) : false;
    });
  },
  { immediate: true },
);
onBeforeUnmount(() => ws.setDirtyCheck(props.connectionId, null));

function closeTab(v: OpenView): void {
  void closeGuarded(viewCacheKey(v), () =>
    ws.closeView(props.connectionId, v.id),
  );
}

const activeColumnsSource = computed(() => {
  const res = activeListResource.value;
  if (!res?.columnsSource) return undefined;
  const params = activeView.value?.params;
  return params
    ? {
        ...res.columnsSource,
        params: { ...res.columnsSource.params, ...params },
      }
    : res.columnsSource;
});

const treeSelectedGroup = computed(() =>
  activeView.value?.kind === "list" ? activeView.value.groupKey : undefined,
);
const treeSelectedUid = computed(() =>
  activeView.value?.kind === "detail" ? activeView.value.ref?.uid : undefined,
);

const liveDetailRows = ref<Record<string, Row>>({});

function resourceKey(ref: ResourceIdentity | undefined | null): string {
  return ref ? `${ref.kind}:${ref.uid}` : "";
}

function mergeLiveDetailRow(row: Row): void {
  const key = resourceKey(row.ref);
  if (!key) return;
  liveDetailRows.value = {
    ...liveDetailRows.value,
    [key]: { ...(liveDetailRows.value[key] ?? {}), ...row },
  };
}

const activeDetailRow = computed(() => {
  const v = activeView.value;
  if (v?.kind !== "detail" || !v.row) return undefined;
  const key = resourceKey(v.ref ?? v.row.ref);
  const live = key ? liveDetailRows.value[key] : undefined;
  return live
    ? { ...v.row, ...live, ref: live.ref ?? v.ref ?? v.row.ref }
    : v.row;
});

const refreshingDetails = ref<Record<string, boolean>>({});
const activeDetailRefreshing = computed(() => {
  const v = activeView.value;
  return v?.kind === "detail" && Boolean(refreshingDetails.value[v.id]);
});

// A detail restored from a snapshot or URL only has its saved summary row, so
// its row is refetched before the detail mounts; tabs and actions gated on row
// fields then match the live resource.
async function refreshRestoredDetail(v: OpenView): Promise<void> {
  const resource = v.ref ? resourceByKind.value.get(v.ref.kind) : undefined;
  if (!v.ref || !resource) {
    ws.markRefreshed(props.connectionId, v.id);
    return;
  }
  refreshingDetails.value = { ...refreshingDetails.value, [v.id]: true };
  const row = await refetchDetailRow(
    props.connectionId,
    resource,
    v.ref,
    v.listParams,
  );
  if (row) mergeLiveDetailRow(row);
  ws.markRefreshed(
    props.connectionId,
    v.id,
    row,
    detailGateFields(resource, props.actions),
  );
  const next = { ...refreshingDetails.value };
  delete next[v.id];
  refreshingDetails.value = next;
}

vueWatch(
  activeView,
  (v) => {
    if (v?.kind === "detail" && v.restored && !refreshingDetails.value[v.id]) {
      void refreshRestoredDetail(v);
    }
  },
  { immediate: true },
);

function workbenchTabTitle(v: OpenView): string {
  return v.subtitle ? `${v.title} - ${v.subtitle} ` : v.title;
}

function openDetail(
  row: Row,
  qualifier?: string,
  parentParams?: Record<string, string>,
): void {
  const resource = row.ref ? resourceByKind.value.get(row.ref.kind) : undefined;
  if (!row.ref || !resource) return;
  mergeLiveDetailRow(row);
  const from = activeView.value;
  const id = "detail:" + row.ref.uid;
  ws.openPreviewView(props.connectionId, {
    id,
    title: row.ref.name,
    subtitle: qualifier || refSubtitle(row.ref),
    kind: "detail",
    ref: row.ref,
    row,
    listParams: from?.kind === "list" ? from.params : parentParams,
  });
  ws.markRefreshed(
    props.connectionId,
    id,
    row,
    detailGateFields(resource, props.actions),
  );
}

function onSelectGroup(key: string): void {
  const group = props.tree.find((g) => g.key === key);
  if (!group) return;
  if (!resolveGroupResource(key)) return;
  ws.openPreviewView(props.connectionId, {
    id: "group:" + key,
    title: group.label,
    icon: group.icon,
    kind: "list",
    groupKey: key,
  });
}

const tabs = computed<OpenView[]>({
  get: () => view.value.views,
  set: (next) => ws.setViews(props.connectionId, next),
});

async function scrollActiveTabIntoView(): Promise<void> {
  await nextTick();
  const activeTab = tabStrip.value?.querySelector<HTMLElement>(
    "[data-active-tab='true']",
  );
  if (!activeTab || typeof activeTab.scrollIntoView !== "function") return;
  activeTab.scrollIntoView({
    block: "nearest",
    inline: "nearest",
    behavior: "smooth",
  });
}

vueWatch(
  () => [view.value.activeViewId, view.value.views.length] as const,
  ([activeId]) => {
    if (activeId) void scrollActiveTabIntoView();
  },
);

function applyActiveDetailEvent(ev: ResourceEvent): void {
  const v = activeView.value;
  if (v?.kind !== "detail" || !v.ref) return;
  if (ev.ref.kind !== v.ref.kind || ev.ref.uid !== v.ref.uid) return;
  if (String(ev.type).toLowerCase() === "deleted") {
    const key = resourceKey(v.ref);
    if (key && liveDetailRows.value[key]) {
      const rest = { ...liveDetailRows.value };
      delete rest[key];
      liveDetailRows.value = rest;
    }
    refreshTree();
    return;
  }
  if (
    !ev.resource ||
    typeof ev.resource !== "object" ||
    Array.isArray(ev.resource)
  ) {
    return;
  }
  const key = resourceKey(v.ref);
  if (!key) return;
  liveDetailRows.value = {
    ...liveDetailRows.value,
    [key]: {
      ...(v.row ?? {}),
      ...(liveDetailRows.value[key] ?? {}),
      ...(ev.resource as Row),
      ref: ev.ref,
    },
  };
}

let stopDetailWatch: (() => void) | undefined;

function stopActiveDetailWatch(): void {
  stopDetailWatch?.();
  stopDetailWatch = undefined;
}

vueWatch(
  () => {
    const v = activeView.value;
    const res = activeDetailResource.value;
    if (v?.kind !== "detail" || !v.ref || !res?.watch) return undefined;
    return { ref: v.ref, source: res.watch };
  },
  (next) => {
    stopActiveDetailWatch();
    if (!next) return;
    stopDetailWatch = watchResource(
      props.connectionId,
      next.source,
      { resource: next.ref, record: activeDetailRow.value ?? null },
      applyActiveDetailEvent,
    );
  },
  { immediate: true },
);

function refreshTree(): void {
  treeRefreshNonce.value += 1;
}

useConnectionInvalidationRefresh({
  connectionId: () => props.connectionId,
  refresh: refreshTree,
});

const confirmClose = useCloseConfirm();
function closeViewTab(viewId: string): void {
  void confirmClose(closeScope("view", props.connectionId, viewId), () =>
    ws.closeView(props.connectionId, viewId),
  );
}

function onListActionDone(): void {
  refreshTree();
}

function onDetailActionDone(action: Action): void {
  refreshTree();
  if (action.onSuccess?.navigate !== "list") return;
  const v = activeView.value;
  if (v?.kind !== "detail" || !v.ref) return;
  const kind = v.ref.kind;
  void closeGuarded(viewCacheKey(v), () => {
    ws.closeView(props.connectionId, v.id);
    if (resourceByKind.value.has(kind)) onSelectList(kind);
  });
}

function onSelectList(kind: string, params?: Record<string, string>): void {
  const res = resourceByKind.value.get(kind);
  if (!res) return;
  const suffix = params
    ? ":" +
      Object.entries(params)
        .map(([k, v]) => `${k}=${v}`)
        .join(",")
    : "";
  ws.openPreviewView(props.connectionId, {
    id: "list:" + kind + suffix,
    title: res.title,
    subtitle: params ? Object.values(params).join(" / ") : undefined,
    kind: "list",
    resourceKind: kind,
    params,
  });
}

const SIDEBAR_MAX_RATIO = 0.6;

let sidebarStartX = 0;
let sidebarStartWidth = 0;
let resizeCursorBefore = "";
let resizeUserSelectBefore = "";

function stopSidebarResize(): void {
  isSidebarResizing.value = false;
  document.documentElement.style.cursor = resizeCursorBefore;
  document.body.style.userSelect = resizeUserSelectBefore;
  window.removeEventListener("pointermove", onSidebarResizeMove);
  window.removeEventListener("pointerup", stopSidebarResize);
}

function maxSidebarWidth(): number {
  const row = workspaceRow.value?.clientWidth ?? 0;
  return row
    ? Math.min(MAX_TREE_SIDEBAR_WIDTH, Math.round(row * SIDEBAR_MAX_RATIO))
    : MAX_TREE_SIDEBAR_WIDTH;
}

function setSidebarWidth(width: number): void {
  const next = Math.min(maxSidebarWidth(), width);
  ws.setTreeSidebarWidth(props.connectionId, next);
}

function onSidebarResizeMove(event: PointerEvent): void {
  setSidebarWidth(sidebarStartWidth + event.clientX - sidebarStartX);
}

function startSidebarResize(event: PointerEvent): void {
  const target = event.currentTarget;
  if (
    target instanceof HTMLElement &&
    typeof target.setPointerCapture === "function"
  ) {
    target.setPointerCapture(event.pointerId);
  }
  isSidebarResizing.value = true;
  resizeCursorBefore = document.documentElement.style.cursor;
  resizeUserSelectBefore = document.body.style.userSelect;
  document.documentElement.style.cursor = "col-resize";
  document.body.style.userSelect = "none";
  sidebarStartX = event.clientX;
  sidebarStartWidth =
    sidebarShell.value?.clientWidth || layout.value.treeSidebarWidth;
  window.addEventListener("pointermove", onSidebarResizeMove);
  window.addEventListener("pointerup", stopSidebarResize);
}

function onSidebarResizeKeydown(event: KeyboardEvent): void {
  if (event.key === "ArrowLeft") {
    event.preventDefault();
    setSidebarWidth(layout.value.treeSidebarWidth - 24);
    return;
  }
  if (event.key === "ArrowRight") {
    event.preventDefault();
    if (layout.value.treeSidebarWidth === 0) {
      setSidebarWidth(MIN_TREE_SIDEBAR_WIDTH);
    } else {
      setSidebarWidth(layout.value.treeSidebarWidth + 24);
    }
    return;
  }
  if (event.key === "Home") {
    event.preventDefault();
    ws.setTreeSidebarWidth(props.connectionId, 0);
    return;
  }
  if (event.key === "End") {
    event.preventDefault();
    setSidebarWidth(MAX_TREE_SIDEBAR_WIDTH);
  }
}

onBeforeUnmount(() => {
  stopSidebarResize();
  stopActiveDetailWatch();
});
</script>

<template>
  <div ref="workspaceRow" class="flex h-full min-h-0">
    <div
      ref="sidebarShell"
      data-test="resource-sidebar-shell"
      class="relative h-full min-h-0 max-w-[60%] shrink-0"
      :style="{ width: `${layout.treeSidebarWidth}px` }"
    >
      <div
        data-test="resource-sidebar"
        class="h-full min-h-0 overflow-hidden border-r border-surface-200 dark:border-surface-800"
        :class="{ 'border-r-0': layout.treeSidebarWidth === 0 }"
      >
        <ResourceTree
          :refresh-key="treeRefreshKey"
          :connection-id="connectionId"
          :groups="tree"
          :selected-group="treeSelectedGroup"
          :selected-uid="treeSelectedUid"
          @select-group="onSelectGroup"
          @select-node="openDetail"
          @select-list="onSelectList"
        />
      </div>
      <div
        data-test="resource-sidebar-resizer"
        role="separator"
        tabindex="0"
        aria-label="Resize resource sidebar"
        aria-orientation="vertical"
        :aria-valuemin="0"
        :aria-valuemax="MAX_TREE_SIDEBAR_WIDTH"
        :aria-valuenow="layout.treeSidebarWidth"
        class="group absolute top-0 -right-1.5 z-10 h-full w-3 cursor-col-resize focus-visible:outline-none"
        @pointerdown="startSidebarResize"
        @keydown="onSidebarResizeKeydown"
      >
        <span
          class="absolute top-0 left-1/2 h-full w-0.5 -translate-x-1/2 bg-surface-300/80 transition-[width,background-color] group-hover:w-1 group-hover:bg-primary-500/50 group-focus-visible:w-1 group-focus-visible:bg-primary-500/60 dark:bg-surface-700/80"
          :class="{ 'w-1 bg-primary-500/70': isSidebarResizing }"
        />
      </div>
    </div>
    <div class="flex min-w-0 flex-1 flex-col overflow-hidden">
      <div
        v-if="view.views.length"
        ref="tabStrip"
        class="shrink-0 overflow-x-auto border-b border-surface-200 bg-surface-50 dark:border-surface-800 dark:bg-surface-900"
      >
        <VueDraggable
          v-model="tabs"
          :animation="150"
          ghost-class="opacity-40"
          class="flex w-max min-w-full items-center gap-1 px-2 py-1"
        >
          <div
            v-for="v in tabs"
            :key="v.id"
            class="group flex shrink-0 cursor-pointer items-center overflow-hidden rounded text-xs transition-colors active:cursor-pointer"
            :class="
              v.id === view.activeViewId
                ? 'bg-surface-0 text-surface-900 shadow-sm dark:bg-surface-800 dark:text-surface-0'
                : 'text-surface-500 hover:text-surface-800 dark:hover:text-surface-200'
            "
          >
            <button
              type="button"
              :title="workbenchTabTitle(v)"
              :aria-label="workbenchTabTitle(v)"
              :data-active-tab="v.id === view.activeViewId ? 'true' : undefined"
              :data-preview-tab="v.preview ? 'true' : undefined"
              class="flex max-w-60 min-w-0 flex-1 items-center gap-1.5 overflow-hidden px-2 py-1 text-left focus-visible:ring-2 focus-visible:ring-primary-500/35 focus-visible:outline-none focus-visible:ring-inset"
              @click="ws.activateView(connectionId, v.id)"
              @dblclick="ws.pinView(connectionId, v.id)"
            >
              <AppIcon v-if="v.icon" :icon="v.icon" :size="13" />
              <span class="flex min-w-0 flex-1 items-baseline gap-1">
                <span
                  class="truncate font-medium"
                  :class="{ italic: v.preview }"
                  >{{ v.title }}</span
                >
                <span
                  v-if="v.subtitle"
                  class="truncate text-[10px] text-surface-400"
                >
                  {{ v.subtitle }}
                </span>
              </span>
            </button>
            <TabPinButton
              :pinned="Boolean(v.pinned)"
              :title="v.title"
              @toggle="ws.togglePinned(connectionId, v.id)"
            />
            <Button
              type="button"
              text
              rounded
              severity="secondary"
              size="small"
              :aria-label="`Close ${v.title}`"
              :pt="{ root: 'h-4 w-4 p-0 opacity-60 hover:opacity-100' }"
              @click.stop="closeTab(v)"
              @dblclick.stop
            >
              <AppIcon :icon="{ type: 'lucide', value: 'x' }" :size="12" />
            </Button>
          </div>
        </VueDraggable>
      </div>

      <div class="min-h-0 flex-1 overflow-hidden">
        <LiveKeepAlive :active-key="activeViewKey" :keys="openViewKeys">
          <SkeletonList
            v-if="activeDetailRefreshing"
            data-test="detail-refreshing"
            :rows="6"
          />
          <DetailView
            v-else-if="
              activeView?.kind === 'detail' &&
              activeDetailResource &&
              activeDetailRow
            "
            :key="`${connectionId}:${activeView.id}`"
            :close-scope="closeScope('view', connectionId, activeView.id)"
            :connection-id="connectionId"
            :pinned="Boolean(activeView.pinned)"
            :detail="activeDetailResource.detail"
            :detail-action-ids="activeDetailResource.actions?.detail ?? []"
            :row="activeDetailRow"
            :actions="actions"
            @select="openDetail"
            @action-done="onDetailActionDone"
          />
          <PanelHost
            v-else-if="activeListResource && activeListSource"
            :key="activeListKey"
            :close-scope="
              activeView && closeScope('view', connectionId, activeView.id)
            "
            :title="activeView?.title"
            :pinned="Boolean(activeView?.pinned)"
            panel="table"
            :connection-id="connectionId"
            :source="activeListSource"
            :config="{
              columns: activeListResource.columns,
              columnsSource: activeColumnsSource,
              watch: activeListResource.watch,
              actionIds: activeListResource.actions?.toolbar ?? [],
              rowActionIds: activeListResource.actions?.row ?? [],
              selectable: activeListResource.actions?.selectable,
            }"
            :actions="actions"
            @select="openDetail"
            @action-done="onListActionDone"
          />
        </LiveKeepAlive>
        <div
          v-if="!activeView"
          class="flex h-full items-center justify-center text-sm text-surface-400"
        >
          Select an item from the tree.
        </div>
      </div>
    </div>
  </div>
</template>
