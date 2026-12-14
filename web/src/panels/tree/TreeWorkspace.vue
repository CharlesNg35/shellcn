<script setup lang="ts">
import { ROW_REF } from "@/types/projection";
import { rowRef, withRowRef } from "@/types/projection";
import {
  computed,
  nextTick,
  onBeforeUnmount,
  ref,
  useId,
  useTemplateRef,
  watch as vueWatch,
  watchEffect,
} from "vue";
import { watch as watchResource } from "@/api/dataSource";
import {
  MAX_TREE_SIDEBAR_WIDTH,
  MIN_TREE_SIDEBAR_WIDTH,
  useWorkspaceStore,
  type OpenView,
} from "@/stores/workspace";
import { useScopeStore } from "@/stores/scope";
import { useConnectionsStore } from "@/stores/connections";
import ResourceTree from "./ResourceTree.vue";
import DetailView from "../detail/DetailView.vue";
import PanelHost from "../core/PanelHost.vue";
import LiveKeepAlive from "../core/LiveKeepAlive";
import AppIcon from "@/components/AppIcon.vue";
import SkeletonList from "@/components/SkeletonList.vue";
import Button from "primevue/button";
import { useMediaQuery } from "@vueuse/core";
import { useShortViewport } from "@/composables/useShortViewport";
import WorkbenchTabStrip from "./WorkbenchTabStrip.vue";
import ResourceContextMenu from "../shared/ResourceContextMenu.vue";
import { useTreeNodeMenu, type TreeMenuTarget } from "./useTreeNodeMenu";
import { refSubtitle, viewForGroup } from "./treeNavigation";
import { useTabHost } from "@/composables/useTabHost";
import {
  detailListParams,
  lookupDetailRow,
  refetchDetailRow,
} from "./detailRowRefresh";
import { detailGateFields } from "./detailGateFields";
import { useConnectionInvalidationRefresh } from "../shared/useConnectionInvalidationRefresh";
import WatchEndedBar from "../shared/WatchEndedBar.vue";
import { useCloseConfirm } from "../core/closeGuard";
import { invalidatesWorkspace } from "../core/actionSuccess";
import {
  MAX_HIDDEN_STATEFUL_TABS,
  useKeptTabNotices,
} from "../core/useKeptTabNotices";
import { closeScope, useCloseGuardsStore } from "@/stores/closeGuards";
import { shortcutKeys } from "@/composables/keymap";
import { provideHeldState } from "../core/heldState";
import type {
  Action,
  ResourceIdentity,
  ResourceEvent,
  ResourceType,
  Row,
  TreeGroup,
} from "@/types/projection";

const paletteHint = shortcutKeys().palette;

const props = defineProps<{
  connectionId: string;
  tree: TreeGroup[];
  resources: ResourceType[];
  actions: Action[];
  defaultNode?: string;
}>();
const viewRegionId = `${useId()}-view`;

const ws = useWorkspaceStore();
const conns = useConnectionsStore();
const connectionName = computed(() => conns.byId(props.connectionId)?.name);
const scope = useScopeStore();
const view = computed(() => ws.view(props.connectionId));
const activeView = computed(() => ws.activeView(props.connectionId));
const layout = computed(() => ws.layout(props.connectionId));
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
const viewNotices = useKeptTabNotices("open resource tabs");
const heldState = provideHeldState();
const closeGuards = useCloseGuardsStore();
// A view can be let go of (and rebuilt when shown again) unless it holds a
// close guard or a mounted tab with client state.
function isDisposableView(key: string): boolean {
  const v = view.value.views.find((x) => viewCacheKey(x) === key);
  if (!v) return true;
  const scope = closeScope("view", props.connectionId, v.id);
  return !closeGuards.isGuarded(scope) && !heldState.holds(scope);
}
// A preview tab that starts holding client state (an open shell, an edit)
// becomes a regular tab, so opening the next resource cannot replace it.
watchEffect(() => {
  for (const v of view.value.views) {
    if (!v.preview) continue;
    if (heldState.holds(closeScope("view", props.connectionId, v.id))) {
      ws.pinView(props.connectionId, v.id);
    }
  }
});
const activeViewKey = computed(() =>
  activeView.value ? viewCacheKey(activeView.value) : null,
);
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

// Lookups of one resource can overlap (two quick actions); only the newest
// may merge, so a slower earlier answer never puts a stale row back.
const detailLookups = new Map<string, number>();

async function fetchLatestDetailRow(
  resource: ResourceType,
  ref: ResourceIdentity,
  listParams?: Record<string, string>,
): Promise<{ row?: Row; latest: boolean }> {
  const key = resourceKey(ref);
  const mine = (detailLookups.get(key) ?? 0) + 1;
  detailLookups.set(key, mine);
  const row = await refetchDetailRow(
    props.connectionId,
    resource,
    ref,
    listParams,
  );
  const latest = detailLookups.get(key) === mine;
  if (row && latest) mergeLiveDetailRow(row);
  return { row, latest };
}

function mergeLiveDetailRow(row: Row): void {
  const key = resourceKey(rowRef(row));
  if (!key) return;
  liveDetailRows.value = {
    ...liveDetailRows.value,
    [key]: { ...(liveDetailRows.value[key] ?? {}), ...row },
  };
}

const activeDetailRow = computed(() => {
  const v = activeView.value;
  if (v?.kind !== "detail" || !v.row) return undefined;
  const key = resourceKey(v.ref ?? rowRef(v.row));
  const live = key ? liveDetailRows.value[key] : undefined;
  return live
    ? withRowRef({ ...v.row, ...live }, rowRef(live) ?? v.ref ?? rowRef(v.row))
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
  const { row, latest } = await fetchLatestDetailRow(
    resource,
    v.ref,
    v.listParams,
  );
  ws.markRefreshed(
    props.connectionId,
    v.id,
    latest ? row : undefined,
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

function openDetail(
  row: Row,
  qualifier?: string,
  parentParams?: Record<string, string>,
): void {
  const ref = rowRef(row);
  const resource = ref ? resourceByKind.value.get(ref.kind) : undefined;
  if (!ref || !resource) return;
  mergeLiveDetailRow(row);
  const from = activeView.value;
  const id = "detail:" + ref.uid;
  ws.openPreviewView(props.connectionId, {
    id,
    title: ref.name,
    subtitle: qualifier || refSubtitle(ref),
    kind: "detail",
    ref,
    row,
    listParams: detailListParams(from, ref, parentParams),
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

// A fresh workspace opens the plugin's declared landing node (usually its
// overview) instead of an empty page.
function land(): void {
  if (view.value.views.length || !props.defaultNode) return;
  const group = props.tree.find((g) => g.key === props.defaultNode);
  if (!group) return;
  const target = viewForGroup(group, props.resources);
  if (!target) return;
  if (target.kind === "detail" && target.row) {
    openDetail(target.row, group.label);
  } else {
    onSelectGroup(group.key);
  }
}

vueWatch(() => [props.tree, props.defaultNode] as const, land, {
  immediate: true,
});

function liveView(v: OpenView): boolean {
  if (v.kind === "detail") {
    return Boolean(v.ref && resourceByKind.value.get(v.ref.kind)?.watch);
  }
  const res = v.resourceKind
    ? resourceByKind.value.get(v.resourceKind)
    : v.groupKey
      ? resolveGroupResource(v.groupKey)
      : undefined;
  return Boolean(res?.watch);
}

function closeViewTabs(ids: string[]): void {
  void confirmClose(
    ids.map((id) => closeScope("view", props.connectionId, id)),
    () => {
      for (const id of ids) ws.closeView(props.connectionId, id);
    },
  );
}

useTabHost({
  tabs: () => view.value.views.map((v) => v.id),
  active: () => view.value.activeViewId,
  activate: (id) => ws.activateView(props.connectionId, id),
  close: (id) => closeViewTab(id),
});

function applyActiveDetailEvent(ev: ResourceEvent): void {
  const v = activeView.value;
  if (v?.kind !== "detail" || !v.ref) return;
  if (ev.ref.kind !== v.ref.kind || ev.ref.uid !== v.ref.uid) return;
  if (String(ev.type).toLowerCase() === "deleted") {
    markDetailGone(v.ref);
    return;
  }
  setDetailGone(v.ref, false);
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
      [ROW_REF]: ev.ref,
    },
  };
}

let stopDetailWatch: (() => void) | undefined;

// A reopened watch may have missed updates to the open object; its row is
// re-read in place, so the detail (and any live tab in it) stays mounted. An
// object the list no longer has was deleted during the gap.
async function resyncActiveDetail(): Promise<void> {
  const v = activeView.value;
  const resource = v?.ref ? resourceByKind.value.get(v.ref.kind) : undefined;
  if (v?.kind !== "detail" || !v.ref || !resource) return;
  let row: Row | undefined;
  try {
    row = await lookupDetailRow(
      props.connectionId,
      resource,
      v.ref,
      v.listParams,
    );
  } catch {
    return;
  }
  if (!row) {
    markDetailGone(v.ref);
    return;
  }
  setDetailGone(v.ref, false);
  mergeLiveDetailRow(row);
}

const goneDetails = ref<Record<string, boolean>>({});

function setDetailGone(id: ResourceIdentity, gone: boolean): void {
  const key = resourceKey(id);
  if (!key || Boolean(goneDetails.value[key]) === gone) return;
  const next = { ...goneDetails.value };
  if (gone) next[key] = true;
  else delete next[key];
  goneDetails.value = next;
}

function markDetailGone(id: ResourceIdentity): void {
  const key = resourceKey(id);
  if (key && liveDetailRows.value[key]) {
    const rest = { ...liveDetailRows.value };
    delete rest[key];
    liveDetailRows.value = rest;
  }
  setDetailGone(id, true);
  refreshTree();
}

const activeDetailGone = computed(() => {
  const v = activeView.value;
  const key = v?.kind === "detail" ? resourceKey(v.ref) : undefined;
  return Boolean(key && goneDetails.value[key]);
});

const detailWatchEnded = ref<string | null>(null);

function stopActiveDetailWatch(): void {
  stopDetailWatch?.();
  stopDetailWatch = undefined;
  detailWatchEnded.value = null;
}

const activeDetailWatch = computed(() => {
  const v = activeView.value;
  const res = activeDetailResource.value;
  if (v?.kind !== "detail" || !v.ref || !res?.watch) return undefined;
  return { ref: v.ref, source: res.watch };
});

function startActiveDetailWatch(): void {
  stopActiveDetailWatch();
  const next = activeDetailWatch.value;
  if (!next) return;
  stopDetailWatch = watchResource(
    props.connectionId,
    next.source,
    { resource: next.ref, record: activeDetailRow.value ?? null },
    applyActiveDetailEvent,
    {
      onResync: () => void resyncActiveDetail(),
      onEnded: (reason) => (detailWatchEnded.value = reason),
    },
  );
}

function reconnectActiveDetail(): void {
  startActiveDetailWatch();
  void resyncActiveDetail();
}

vueWatch(activeDetailWatch, startActiveDetailWatch, { immediate: true });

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

// A resource with a watch hears about its own change; any other one has its
// row refetched, so the detail header shows the state the action left.
async function refetchActiveDetailRow(): Promise<void> {
  const v = activeView.value;
  const resource = activeDetailResource.value;
  if (v?.kind !== "detail" || !v.ref || !resource || resource.watch) return;
  await fetchLatestDetailRow(resource, v.ref, v.listParams);
}

function onDetailActionDone(action: Action): void {
  // A changing action already invalidated the workspace, which refreshes the tree.
  if (!invalidatesWorkspace(action)) refreshTree();
  if (action.onSuccess?.navigate !== "list") {
    void refetchActiveDetailRow();
    return;
  }
  const v = activeView.value;
  if (v?.kind !== "detail" || !v.ref) return;
  const kind = v.ref.kind;
  void confirmClose(closeScope("view", props.connectionId, v.id), () => {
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

// Below 1024px the tree floats over the content and closes after a pick.
const narrow = useMediaQuery("(max-width: 1023.98px)");
const short = useShortViewport();
// On a short screen one open view is already named by its panel title.
const showStrip = computed(
  () => view.value.views.length > (short.value ? 1 : 0),
);
const treeHidden = computed(() => layout.value.treeSidebarWidth === 0);
const treeKey = shortcutKeys().tree;
const treeOverlay = ref(false);
function closeOverlay(): void {
  if (narrow.value) treeOverlay.value = false;
}

function openTarget(t: TreeMenuTarget): void {
  if (t.row) openDetail(t.row, t.qualifier, t.parentParams);
  else if (t.groupKey) onSelectGroup(t.groupKey);
  else if (t.resourceKind) onSelectList(t.resourceKind, t.listParams);
  closeOverlay();
}

const resourceTree =
  useTemplateRef<InstanceType<typeof ResourceTree>>("resourceTree");
const nodeMenuHost =
  useTemplateRef<InstanceType<typeof ResourceContextMenu>>("nodeMenuHost");
const nodeMenu = useTreeNodeMenu({
  connectionId: () => props.connectionId,
  actions: () => props.actions,
  resource: (kind) => resourceByKind.value.get(kind),
  open: openTarget,
  openPinned: (t) => {
    openTarget(t);
    const id = view.value.activeViewId;
    if (id) ws.pinView(props.connectionId, id);
  },
  refresh: (t) => void resourceTree.value?.refreshNode(t.key),
  onDone: refreshTree,
});

// The node a menu was opened on gets focus back when the menu closes without
// handing it elsewhere (a dialog an action opened keeps it).
let nodeMenuReturn: HTMLElement | null = null;

function onNodeMenuHide(): void {
  const node = nodeMenuReturn;
  nodeMenuReturn = null;
  void nextTick(() => {
    const active = document.activeElement;
    const lost =
      !active ||
      active === document.body ||
      Boolean(
        active.closest(
          '[data-test="grid-context-menu"], [data-test="grid-row-menu"]',
        ),
      );
    if (node?.isConnected && lost) {
      node.focus();
    }
  });
}

function onNodeMenu(t: TreeMenuTarget, at: MouseEvent | HTMLElement): void {
  nodeMenu.target.value = t;
  nodeMenuReturn =
    at instanceof HTMLElement
      ? at
      : ((at.target as HTMLElement | null)?.closest<HTMLElement>(
          '[role="treeitem"]',
        ) ?? null);
  void nextTick(() => {
    if (at instanceof HTMLElement) nodeMenuHost.value?.openAt(at);
    else nodeMenuHost.value?.showAt(at);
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
  <div ref="workspaceRow" class="relative flex h-full min-h-0">
    <div
      v-if="narrow && treeOverlay"
      class="absolute inset-0 z-20 bg-surface-950/20"
      aria-hidden="true"
      @click="treeOverlay = false"
    />
    <div
      v-show="!narrow || treeOverlay"
      ref="sidebarShell"
      data-test="resource-sidebar-shell"
      class="h-full min-h-0 shrink-0"
      :class="
        narrow
          ? 'absolute inset-y-0 left-0 z-30 w-72 max-w-[85%] bg-surface-0 shadow-2xl dark:bg-surface-950'
          : 'relative max-w-[60%]'
      "
      :style="narrow ? undefined : { width: `${layout.treeSidebarWidth}px` }"
    >
      <div
        data-test="resource-sidebar"
        class="h-full min-h-0 overflow-hidden border-r border-surface-200 dark:border-surface-800"
        :class="{ 'invisible border-r-0': treeHidden && !narrow }"
      >
        <ResourceTree
          ref="resourceTree"
          :refresh-key="treeRefreshKey"
          :connection-id="connectionId"
          :connection-name="connectionName"
          :groups="tree"
          :selected-group="treeSelectedGroup"
          :selected-uid="treeSelectedUid"
          @select-group="(k) => (onSelectGroup(k), closeOverlay())"
          @select-node="(r, q, p) => (openDetail(r, q, p), closeOverlay())"
          @select-list="(k, p) => (onSelectList(k, p), closeOverlay())"
          @node-menu="onNodeMenu"
        />
      </div>
      <div
        v-if="!narrow"
        data-test="resource-sidebar-resizer"
        role="separator"
        :tabindex="treeHidden ? -1 : 0"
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
        v-if="narrow || showStrip || treeHidden"
        class="flex shrink-0 items-stretch border-b border-surface-200 bg-surface-50 dark:border-surface-800 dark:bg-surface-900"
      >
        <Button
          v-if="!narrow"
          class="mx-1 shrink-0 self-center"
          text
          rounded
          size="small"
          severity="secondary"
          :aria-expanded="!treeHidden"
          :aria-label="treeHidden ? 'Show resource tree' : 'Hide resource tree'"
          :title="`${treeHidden ? 'Show' : 'Hide'} the resource tree (${treeKey})`"
          data-test="resource-tree-collapse"
          @click="ws.toggleTreeSidebar(connectionId)"
        >
          <AppIcon
            :icon="{
              type: 'lucide',
              value: treeHidden ? 'panel-left-open' : 'panel-left-close',
            }"
            :size="15"
          />
        </Button>
        <Button
          v-if="narrow"
          class="mx-1 shrink-0 self-center"
          text
          size="small"
          severity="secondary"
          :aria-expanded="treeOverlay"
          aria-label="Show resource tree"
          data-test="resource-tree-toggle"
          @click="treeOverlay = !treeOverlay"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'list-tree' }" :size="15" />
          <span class="text-xs">Browse</span>
        </Button>
        <WorkbenchTabStrip
          v-if="showStrip"
          class="min-w-0 flex-1 border-b-0!"
          :connection-id="connectionId"
          :views="view.views"
          :active-id="view.activeViewId"
          :is-live="liveView"
          :controls="viewRegionId"
          @activate="ws.activateView(connectionId, $event)"
          @pin="ws.pinView(connectionId, $event)"
          @toggle-pinned="ws.togglePinned(connectionId, $event)"
          @close="closeViewTab"
          @close-many="closeViewTabs"
          @reorder="ws.setViews(connectionId, $event)"
        />
      </div>

      <WatchEndedBar
        :reason="detailWatchEnded"
        @reconnect="reconnectActiveDetail"
      />
      <div :id="viewRegionId" class="min-h-0 flex-1 overflow-hidden">
        <LiveKeepAlive
          :active-key="activeViewKey"
          :keys="openViewKeys"
          :max-stateful="MAX_HIDDEN_STATEFUL_TABS"
          :disposable="isDisposableView"
          @limit="viewNotices.onLimit"
        >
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
            :gone="activeDetailGone"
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
              controls: activeListResource.controls,
              watch: activeListResource.watch,
              actionIds: activeListResource.actions?.toolbar ?? [],
              rowActionIds: activeListResource.actions?.row ?? [],
              menuActionIds: activeListResource.actions?.detail ?? [],
              selectable: activeListResource.actions?.selectable,
            }"
            :actions="actions"
            @select="openDetail"
            @action-done="onListActionDone"
          />
        </LiveKeepAlive>
        <div
          v-if="!activeView"
          class="flex h-full flex-col items-center justify-center gap-2 p-6 text-center text-sm text-muted-color"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'mouse-pointer-click' }"
            :size="22"
          />
          <p>Select an item from the tree.</p>
          <p class="text-xs">
            Press
            <kbd
              class="rounded border border-surface-300 px-1 font-mono text-[11px] dark:border-surface-700"
              >{{ paletteHint }}</kbd
            >
            to search everything.
          </p>
        </div>
      </div>
    </div>
    <ResourceContextMenu
      ref="nodeMenuHost"
      :connection-id="connectionId"
      :menu="nodeMenu.menu"
      :model="nodeMenu.model.value"
      @hide="onNodeMenuHide"
    />
  </div>
</template>
