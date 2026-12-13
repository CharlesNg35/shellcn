<script setup lang="ts">
import { computed, nextTick, onMounted, ref, toRef, watch } from "vue";
import {
  refDebounced,
  useEventListener,
  useStorage,
  useTimeoutFn,
  useVirtualList,
} from "@vueuse/core";
import { VueDraggable } from "vue-draggable-plus";
import Button from "primevue/button";
import ContextMenu from "primevue/contextmenu";
import Menu from "primevue/menu";
import type { MenuItem } from "primevue/menuitem";
import { useConnectionsStore } from "../stores/connections";
import { useWorkspaceStore } from "../stores/workspace";
import { useAuthStore } from "../stores/auth";
import { useNotify } from "../composables/useNotify";
import { useConfirmAction } from "../composables/useConfirmAction";
import { useConnectionCommands } from "../composables/useConnectionCommands";
import AppIcon from "./AppIcon.vue";
import ConnectionSidebarItem from "./ConnectionSidebarItem.vue";
import ConnectionFolderDialog from "./ConnectionFolderDialog.vue";
import ConnectionFolderRow from "./sidebar/ConnectionFolderRow.vue";
import {
  buildConnectionTree,
  collectLayout,
  flattenRows,
  moveRow,
  type SidebarRow,
} from "./sidebar/connectionRows";
import type {
  ConnectionFolderNode,
  ConnectionTreeItem,
} from "./connectionTree";
import type { ConnectionFolder, ConnectionSummary } from "../types/projection";

const props = defineProps<{
  activeId: string | null;
  query: string;
  collapsed?: boolean;
}>();

const emit = defineEmits<{
  expand: [];
}>();

// Every row is the same height, so a list of any size renders only the rows
// in view. Small lists render whole so drag-and-drop can auto-scroll.
const ROW_HEIGHT = 44;
const VIRTUALIZE_ABOVE = 150;

const conns = useConnectionsStore();
const ws = useWorkspaceStore();
const auth = useAuthStore();
const notify = useNotify();
const commands = useConnectionCommands();
const { confirmDanger } = useConfirmAction();

const tree = ref<ConnectionTreeItem[]>([]);
const dragging = ref(false);
const settling = ref(false);
const hoverSuppressed = computed(() => dragging.value || settling.value);
const droppedId = ref<string | undefined>();
const listScrolled = ref(false);
const initialAutoScrollId = ref(props.activeId);

const { start: startDropFade, stop: stopDropFade } = useTimeoutFn(
  () => {
    droppedId.value = undefined;
  },
  1500,
  { immediate: false },
);

const expanded = useStorage<Record<string, boolean>>(
  "shellcn:connection-folders:expanded",
  {},
  localStorage,
  { mergeDefaults: true },
);
const activeOnly = ref(false);
const searchQuery = refDebounced(toRef(props, "query"), 150);

const filtering = computed(
  () => Boolean(props.query.trim()) || activeOnly.value,
);
const showFolderDialog = ref(false);
const editingFolder = ref<ConnectionFolder | null>(null);
const savingLayout = ref(false);
let pendingPersist = false;

const pluginTitles = computed(
  () => new Map(conns.plugins.map((p) => [p.name, p.title])),
);

function searchText(c: ConnectionSummary): string {
  return [
    c.name,
    c.protocol,
    pluginTitles.value.get(c.protocol),
    c.environment,
    c.ownerName,
  ]
    .filter(Boolean)
    .join(" ");
}

function rebuildLists(): void {
  tree.value = buildConnectionTree(conns.connections, conns.folders, {
    query: searchQuery.value,
    activeOnly: activeOnly.value,
    isConnected: ws.isConnected,
    searchText,
  });
}

watch(
  () =>
    [
      conns.connections,
      conns.folders,
      conns.plugins,
      searchQuery.value,
      activeOnly.value,
      ws.connected,
    ] as const,
  rebuildLists,
  { immediate: true, deep: true },
);

const rows = computed<SidebarRow[]>(() =>
  flattenRows(
    tree.value,
    (id) => filtering.value || Boolean(expanded.value[id]),
    Boolean(props.collapsed),
  ),
);
const virtual = computed(() => rows.value.length > VIRTUALIZE_ABOVE);
const {
  list: virtualRows,
  containerProps,
  wrapperProps,
} = useVirtualList(rows, { itemHeight: ROW_HEIGHT, overscan: 12 });
const scrollEl = containerProps.ref;
const renderedRows = computed(() =>
  virtual.value
    ? virtualRows.value
    : rows.value.map((data, index) => ({ data, index })),
);
const renderedStart = computed(() => renderedRows.value[0]?.index ?? 0);

const reorderDisabled = computed(
  () => filtering.value || Boolean(props.collapsed),
);

const emptyFiltered = computed(
  () =>
    conns.loaded &&
    conns.connections.length > 0 &&
    filtering.value &&
    !rows.value.length,
);

useEventListener(scrollEl, "pointermove", () => {
  if (settling.value) settling.value = false;
  if (droppedId.value) {
    droppedId.value = undefined;
    stopDropFade();
  }
});

watch(
  () => props.activeId,
  (id, previousId) => {
    if (
      previousId !== undefined &&
      initialAutoScrollId.value &&
      id !== initialAutoScrollId.value
    ) {
      initialAutoScrollId.value = null;
    }
    if (!id) return;
    const conn = conns.byId(id);
    if (conn?.folderId) openFolder(conn.folderId);
  },
  { immediate: true },
);

watch(
  () => [props.activeId, conns.loaded, rows.value.length] as const,
  () => {
    if (initialAutoScrollId.value) void revealActiveRow();
  },
  { immediate: true, flush: "post" },
);

function activeRowIndex(): number {
  const conn = props.activeId ? conns.byId(props.activeId) : undefined;
  if (!conn) return -1;
  const own = rows.value.findIndex((r) => r.key === `c:${conn.id}`);
  if (own >= 0 || !conn.folderId) return own;
  return rows.value.findIndex((r) => r.key === `f:${conn.folderId}`);
}

async function revealActiveRow(): Promise<void> {
  if (props.activeId !== initialAutoScrollId.value) {
    initialAutoScrollId.value = null;
    return;
  }
  const index = activeRowIndex();
  const el = scrollEl.value;
  if (index < 0 || !el || dragging.value) return;
  await nextTick();
  const target = index * ROW_HEIGHT - (el.clientHeight - ROW_HEIGHT) / 2;
  el.scrollTop = Math.max(0, target);
  initialAutoScrollId.value = null;
  updateScrollShadow();
}

function openFolder(folderId: string): void {
  if (expanded.value[folderId]) return;
  expanded.value = { ...expanded.value, [folderId]: true };
}

function toggleFolder(id: string): void {
  expanded.value = { ...expanded.value, [id]: !expanded.value[id] };
}

// A 56px rail cannot show a nested tree, so a folder tap widens the sidebar
// and opens that folder in the full list.
function revealFolder(id: string): void {
  expanded.value = { ...expanded.value, [id]: true };
  emit("expand");
}

function openNewFolder(): void {
  editingFolder.value = null;
  showFolderDialog.value = true;
}

const folderMenu = ref<InstanceType<typeof Menu> | null>(null);
const menuFolder = ref<ConnectionFolderNode | null>(null);
const folderMenuItems: MenuItem[] = [
  {
    label: "Rename",
    icon: "pencil",
    command: () => {
      if (!menuFolder.value) return;
      editingFolder.value = menuFolder.value;
      showFolderDialog.value = true;
    },
  },
  { separator: true },
  {
    label: "Delete",
    icon: "trash",
    command: () => menuFolder.value && askDeleteFolder(menuFolder.value),
  },
];

function openFolderMenu(event: MouseEvent, folder: ConnectionFolderNode): void {
  menuFolder.value = folder;
  folderMenu.value?.toggle(event);
}

function askDeleteFolder(folder: ConnectionFolder): void {
  confirmDanger({
    header: "Delete folder",
    message: `Delete "${folder.name}"? Its connections will move to the main list.`,
    acceptLabel: "Delete",
    accept: async () => {
      await conns.deleteFolder(folder.id);
      notify.success("Folder deleted", folder.name);
      rebuildLists();
    },
  });
}

const connectionMenu = ref<InstanceType<typeof ContextMenu> | null>(null);
const connectionMenuItems = ref<MenuItem[]>([]);

function openConnectionMenu(event: MouseEvent, c: ConnectionSummary): void {
  connectionMenuItems.value = commands.menuItems(c);
  connectionMenu.value?.show(event);
}

async function persistLayout(): Promise<void> {
  if (savingLayout.value) {
    pendingPersist = true;
    return;
  }
  savingLayout.value = true;
  try {
    pendingPersist = false;
    const { items, folders } = collectLayout(tree.value);
    await conns.saveLayout(items, folders);
  } catch (e) {
    notify.error("Could not save sidebar order", (e as Error).message);
    await conns.refresh();
    rebuildLists();
  } finally {
    savingLayout.value = false;
    if (pendingPersist) void persistLayout();
  }
}

function applyOptimisticLayout(): void {
  const { items, folders } = collectLayout(tree.value);
  const itemById = new Map(items.map((item) => [item.connectionId, item]));
  conns.connections = conns.connections.map((connection) => {
    const item = itemById.get(connection.id);
    return item
      ? { ...connection, folderId: item.folderId, sortOrder: item.sortOrder }
      : connection;
  });
  const folderById = new Map(folders.map((f) => [f.folderId, f]));
  conns.folders = conns.folders.map((folder) => {
    const item = folderById.get(folder.id);
    return item
      ? { ...folder, parentId: item.parentId, sortOrder: item.sortOrder }
      : folder;
  });
}

function onDragStart(): void {
  dragging.value = true;
  settling.value = false;
}

function onDragEnd(event?: { oldIndex?: number; newIndex?: number }): void {
  dragging.value = false;
  if (reorderDisabled.value) return;
  const from = event?.oldIndex;
  const to = event?.newIndex;
  if (from !== undefined && to !== undefined && from !== to) {
    const start = renderedStart.value;
    const moved = rows.value[start + from];
    tree.value = moveRow(tree.value, rows.value, start + from, start + to);
    droppedId.value =
      moved?.kind === "folder" ? moved.folder.id : moved?.connection.id;
    if (droppedId.value) startDropFade();
  }
  settling.value = true;
  applyOptimisticLayout();
  void nextTick(updateScrollShadow);
  void persistLayout();
}

function updateScrollShadow(): void {
  listScrolled.value = (scrollEl.value?.scrollTop ?? 0) > 2;
}

onMounted(() => {
  updateScrollShadow();
  if (initialAutoScrollId.value) void revealActiveRow();
});

function go(connection: ConnectionSummary): void {
  if (dragging.value) return;
  commands.open(connection.id);
}

defineExpose({ rows });
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col">
    <div
      v-if="!collapsed"
      class="flex items-center justify-between px-2 pt-3 pb-1"
    >
      <p class="text-xs font-medium tracking-wide text-muted-color uppercase">
        Connections
        <span
          v-if="conns.loaded && conns.connections.length"
          class="ml-1 font-normal tracking-normal normal-case"
          data-test="connection-count"
          >{{ conns.connections.length }}</span
        >
      </p>
      <div class="flex items-center gap-0.5">
        <Button
          text
          rounded
          severity="secondary"
          size="small"
          :title="
            activeOnly ? 'Showing active only' : 'Show active connections only'
          "
          :aria-label="
            activeOnly ? 'Show all connections' : 'Show active connections only'
          "
          :aria-pressed="activeOnly"
          @click="activeOnly = !activeOnly"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'activity' }"
            :size="15"
            :class="activeOnly ? 'text-primary-500' : ''"
          />
        </Button>
        <Button
          v-if="auth.canCreate"
          text
          rounded
          severity="secondary"
          size="small"
          title="New folder"
          aria-label="New folder"
          @click="openNewFolder()"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'folder-plus' }"
            :size="15"
          />
        </Button>
        <slot name="create" />
      </div>
    </div>

    <div class="relative min-h-0 flex-1">
      <div
        data-sidebar-scroll-shadow
        class="pointer-events-none absolute inset-x-0 top-0 z-10 h-3 bg-linear-to-b from-surface-950/5 to-transparent transition-opacity duration-150 dark:from-black/20"
        :class="listScrolled ? 'opacity-100' : 'opacity-0'"
        aria-hidden="true"
      />
      <div
        v-bind="containerProps"
        data-sidebar-scroll-region
        class="connection-sidebar-list h-full overflow-y-auto py-1"
        :class="{
          'connection-sidebar-list--dragging': hoverSuppressed,
          'overflow-x-hidden': collapsed,
        }"
        @scroll="updateScrollShadow"
      >
        <div
          :style="virtual ? wrapperProps.style : undefined"
          role="list"
          :aria-label="`Connections (${conns.connections.length})`"
        >
          <VueDraggable
            :model-value="renderedRows"
            handle=".connection-sidebar-drag-item"
            :disabled="reorderDisabled"
            :scroll="!virtual"
            :animation="150"
            chosen-class="connection-sidebar-sortable-chosen"
            drag-class="connection-sidebar-sortable-drag"
            ghost-class="connection-sidebar-sortable-ghost"
            @start="onDragStart"
            @end="onDragEnd"
          >
            <div
              v-for="{ data: row } in renderedRows"
              :key="row.key"
              role="listitem"
              class="h-11 pb-1"
              :class="row.depth ? 'pl-4' : ''"
              :data-row-key="row.key"
            >
              <ConnectionSidebarItem
                v-if="row.kind === 'connection'"
                :connection="row.connection"
                :active="activeId === row.connection.id"
                :dragging="hoverSuppressed"
                :highlighted="row.connection.id === droppedId"
                :collapsed="collapsed"
                @open="go"
                @menu="openConnectionMenu"
              />
              <ConnectionFolderRow
                v-else
                :folder="row.folder"
                :count="row.count"
                :expanded="row.expanded"
                :collapsed="collapsed"
                :dragging="hoverSuppressed"
                :highlighted="row.folder.id === droppedId"
                @toggle="toggleFolder"
                @reveal="revealFolder"
                @menu="openFolderMenu"
              />
            </div>
          </VueDraggable>
        </div>

        <div
          v-if="!conns.loaded"
          class="space-y-1.5 pt-1"
          :class="collapsed ? 'px-0' : 'px-1'"
        >
          <div
            v-for="n in 5"
            :key="n"
            class="animate-pulse bg-surface-200/60 dark:bg-surface-800/60"
            :class="
              collapsed ? 'mx-auto h-9 w-9 rounded-full' : 'h-9 rounded-md'
            "
          />
        </div>
        <p
          v-else-if="emptyFiltered && !collapsed"
          class="px-2 py-6 text-center text-sm text-muted-color"
          role="status"
        >
          {{
            query.trim()
              ? `No connections match "${query}".`
              : "No active connections."
          }}
        </p>
        <div
          v-else-if="conns.loaded && !conns.connections.length && !collapsed"
          class="flex flex-col items-center gap-1.5 px-4 py-10 text-center"
        >
          <span
            class="mb-1 flex h-10 w-10 items-center justify-center rounded-full bg-surface-100 text-muted-color dark:bg-surface-800"
          >
            <AppIcon :icon="{ type: 'lucide', value: 'server' }" :size="18" />
          </span>
          <p class="text-sm font-medium text-surface-600 dark:text-surface-300">
            No connections yet
          </p>
          <p class="text-xs text-muted-color">
            Use the + above to add your first one.
          </p>
        </div>
      </div>
    </div>

    <Menu ref="folderMenu" :model="folderMenuItems" popup>
      <template #itemicon="{ item }">
        <AppIcon
          v-if="typeof item.icon === 'string'"
          :icon="{ type: 'lucide', value: item.icon }"
          :size="14"
        />
      </template>
    </Menu>
    <ContextMenu ref="connectionMenu" :model="connectionMenuItems">
      <template #itemicon="{ item }">
        <AppIcon
          v-if="typeof item.icon === 'string'"
          :icon="{ type: 'lucide', value: item.icon }"
          :size="14"
        />
      </template>
    </ContextMenu>

    <ConnectionFolderDialog
      v-model:visible="showFolderDialog"
      :folder="editingFolder"
      @saved="rebuildLists"
    />
  </div>
</template>

<style scoped>
.connection-sidebar-list--dragging :deep(.connection-sidebar-drag-item:hover),
.connection-sidebar-list :deep(.connection-sidebar-sortable-chosen),
.connection-sidebar-list :deep(.connection-sidebar-sortable-drag) {
  background-color: transparent;
}

.connection-sidebar-list :deep(.connection-sidebar-sortable-ghost) {
  background-color: transparent;
  opacity: 0.4;
}
</style>
