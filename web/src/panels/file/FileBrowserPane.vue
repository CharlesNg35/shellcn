<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { useClipboard, useElementSize, useLocalStorage } from "@vueuse/core";
import { fetchPage } from "@/api/dataSource";
import {
  FileOperation,
  type FileBrowserConfig,
  type FileEntry,
} from "@/types/projection";
import type { FileBrowserEnd } from "@/api/transfers";
import type { PanelProps } from "../core/types";
import { useTransferStore } from "./transfers/useTransferStore";
import FileAlerts from "./FileAlerts.vue";
import FileBrowserDialogs from "./FileBrowserDialogs.vue";
import FileControls from "./FileControls.vue";
import FileCrumbs from "./FileCrumbs.vue";
import FileDropOverlay from "./FileDropOverlay.vue";
import FileEntryGrid from "./FileEntryGrid.vue";
import FileLinkDialog from "./FileLinkDialog.vue";
import FileNavigation from "./FileNavigation.vue";
import FileSearchResults from "./FileSearchResults.vue";
import FileSelectionBar from "./FileSelectionBar.vue";
import FileSplitView from "./FileSplitView.vue";
import FileStatusBar from "./FileStatusBar.vue";
import FileToolbar from "./FileToolbar.vue";
import FileTransferTray from "./transfers/FileTransferTray.vue";
import ResourceContextMenu from "../shared/ResourceContextMenu.vue";
import { useConnectionInvalidationRefresh } from "../shared/useConnectionInvalidationRefresh";
import PrivilegedSaveDialog from "../shared/PrivilegedSaveDialog.vue";
import { usePrivilegedSave } from "../shared/usePrivilegedSave";
import { useStreamControls } from "../shared/useStreamControls";
import {
  PAGE_SIZE,
  useDirectoryListing,
  type FileListPage,
} from "./composables/useDirectoryListing";
import { useFileActions } from "./composables/useFileActions";
import { useFileContextMenu } from "./composables/useFileContextMenu";
import { useFileFeedback } from "./composables/useFileFeedback";
import { useFileMutations } from "./composables/useFileMutations";
import { useFilePreview } from "./composables/useFilePreview";
import { useFileRoutes } from "./composables/useFileRoutes";
import { useFileSearch } from "./composables/useFileSearch";
import { useFileSelection } from "./composables/useFileSelection";
import { useFileStats } from "./composables/useFileStats";
import { useFileView } from "./composables/useFileView";
import { useFolderHistory } from "./composables/useFolderHistory";
import { useFileNavigation } from "./composables/useFileNavigation";
import { useFollowShell } from "./composables/useFollowShell";
import FileFollowShell from "./FileFollowShell.vue";
import FileFollowPaused from "./FileFollowPaused.vue";
import AppAlert from "@/components/AppAlert.vue";
import { useFileUploads } from "./composables/useFileUploads";
import { usePaneDrop } from "./composables/usePaneDrop";
import { useSearchNavigation } from "./composables/useSearchNavigation";
import { usePaneKeys } from "./composables/usePaneKeys";
import { PanelCommand, usePanelCommand } from "@/composables/panelCommands";

export interface PanePeer {
  cwd: string;
  refresh: () => Promise<void>;
  // The file browser the other pane shows, which may be another connection's.
  end: FileBrowserEnd;
}

const props = defineProps<
  PanelProps & {
    // The other pane in dual-pane mode; selections copy and move to it.
    peer?: PanePeer | null;
    dual?: boolean;
  }
>();
const emit = defineEmits<{
  "toggle-dual": [];
  focus: [];
  "switch-pane": [];
}>();

const controls = computed(
  () => (props.config as FileBrowserConfig | undefined)?.controls ?? [],
);
const streamControls = useStreamControls(props.connectionId, controls, {
  resource: props.resource,
  record: props.record,
});
const controlValues = streamControls.values;

const routes = useFileRoutes(props, controlValues);
const feedback = useFileFeedback();
const { mutating, operation } = feedback;
const connectionId = () => props.connectionId;
const startPath = computed(
  () => props.source?.params?.[routes.pathParam.value] ?? ".",
);

const privilegedSave = usePrivilegedSave(props);
const preview = useFilePreview({
  connectionId,
  routes,
  feedback,
  privileged: privilegedSave,
  afterSave: async (entry) => {
    await listing.load(listing.cwd.value, true);
    const updated = listing.entries.value.find((e) => e.path === entry.path);
    if (updated) await preview.select(updated);
  },
});
const { selected, confirmBeforeDiscard } = preview;

const listing = useDirectoryListing({
  initialPath: startPath.value,
  fetchPage: (path, cursor, signal) =>
    fetchPage<FileEntry>(
      props.connectionId,
      { routeId: props.source!.routeId, params: routes.params(path) },
      routes.ctx.value,
      { cursor, limit: PAGE_SIZE },
      signal,
      // A failed listing shows in place; a failed "load more" or refresh page
      // has its own toast.
      { inlineErrors: true },
    ) as Promise<FileListPage>,
  onReset: () => {
    transfers.warning.value = "";
    preview.reset();
    selection.clear();
    view.filter.value = "";
    search.close();
  },
  onError: feedback.notifyError,
});
const { cwd, entries } = listing;

const view = useFileView(entries);
const selection = useFileSelection(view.filtered);
const stats = useFileStats(view.filtered, selection.entries);
const history = useFolderHistory(
  () => `${props.connectionId}:${props.source?.routeId ?? ""}`,
  cwd,
);

// Reloads the current folder after an operation, keeping filter, selection
// and scroll; the preview closes only if its file is gone.
async function refresh(): Promise<void> {
  if (!props.source) return;
  await listing.load(cwd.value, true);
  const open = selected.value;
  if (open && !entries.value.some((e) => e.path === open.path)) preview.reset();
}

const body = ref<InstanceType<typeof FileSplitView> | null>(null);
const nav = useFileNavigation({
  listing,
  history,
  cwd,
  guard: confirmBeforeDiscard,
  canList: () => Boolean(props.source),
  focus: (path) => body.value?.focusEntry(path),
});

const search = useFileSearch({ connectionId, routes });
const panelEl = ref<HTMLElement | null>(null);
const uploads = useFileUploads({
  connectionId,
  routes,
  feedback,
  cwd,
  dropZone: panelEl,
  refresh,
});
const { transfers } = uploads;

const mutations = useFileMutations({
  connectionId,
  routes,
  feedback,
  cwd: () => cwd.value,
  refresh: async () => {
    await refresh();
    await props.peer?.refresh();
  },
});

const actions = useFileActions({
  routes,
  selection,
  mutations,
  selected,
  cwd: () => cwd.value,
  select: (entry) => guardedSelectEntry(entry),
  focusList: () => body.value?.focusActive(),
});

const viewMode = ref<"split" | "grid">("split");
const previewOpen = ref(false);
const canDownload = computed(() =>
  Boolean(routes.download.value && selected.value && !selected.value.isDir),
);

// The preview pane is off until asked for, and remembered. A narrow panel has
// no room for it, so opening a file there uses the preview dialog.
const { width: panelWidth } = useElementSize(panelEl);
const previewEnabled = useLocalStorage("shellcn.files.preview", false);
const splitSizes = useLocalStorage<number[]>(
  "shellcn.files.split.v2",
  [64, 36],
);
const narrow = computed(() => panelWidth.value > 0 && panelWidth.value < 720);
const previewShown = computed(
  () =>
    previewEnabled.value &&
    viewMode.value === "split" &&
    !narrow.value &&
    Boolean(selected.value && !selected.value.isDir),
);
watch(previewShown, (shown) => shown && void preview.load());

const statusLabel = computed(() => {
  if (operation.value === "save") return "Saving file";
  if (operation.value === "mkdir") return "Creating folder";
  if (operation.value === "rename") return "Renaming item";
  if (operation.value === "delete") return "Deleting item";
  return "";
});

function onControlChange(): void {
  void confirmBeforeDiscard(() => nav.restart(startPath.value));
}

async function guardedSelectEntry(entry: FileEntry): Promise<void> {
  await confirmBeforeDiscard(() =>
    preview.select(entry, previewEnabled.value && !narrow.value),
  );
}

async function openEntry(entry: FileEntry): Promise<void> {
  if (entry.isDir) {
    await nav.openFolder(entry);
    return;
  }
  await confirmBeforeDiscard(async () => {
    await preview.select(entry);
    if (!previewShown.value) previewOpen.value = true;
  });
}

// Nothing in the pane would be lost or interrupted by reloading or moving.
const idle = () =>
  !preview.dirty.value && !mutating.value && !actions.anyOpen.value;

const shell = useFollowShell({
  connectionId: () => props.connectionId,
  resource: () => props.resource,
  cwd,
  go: nav.go,
  canMove: idle,
});
const shellFollowing = shell.following;

useConnectionInvalidationRefresh({
  connectionId: () => props.connectionId,
  refresh,
  canRefresh: idle,
});

function downloadSelected(): void {
  if (selected.value) transfers.download(selected.value);
}

function closePreview(): void {
  previewEnabled.value = false;
}

const crumbs = ref<InstanceType<typeof FileCrumbs> | null>(null);

function editPath(): void {
  void crumbs.value?.edit();
}

const locationCommand = usePanelCommand(
  panelEl,
  PanelCommand.Location,
  editPath,
);

const onPanelKeydown = usePaneKeys({
  editPath,
  toggleDual: () => emit("toggle-dual"),
  back: nav.back,
  forward: nav.forward,
  up: nav.up,
  properties: () =>
    selected.value && actions.propertiesFromList(selected.value),
  switchPane: () => {
    if (!props.dual) return false;
    emit("switch-pane");
    return true;
  },
});

const searchNav = useSearchNavigation({
  search,
  nav,
  view,
  entries,
  cwd,
  guard: confirmBeforeDiscard,
  select: guardedSelectEntry,
  focus: (path) => body.value?.focusEntry(path),
  focusActive: () => body.value?.focusActive(),
});

const { copy: copyText } = useClipboard({ legacy: true });
const linkEntry = ref<FileEntry | null>(null);
const linkOpen = ref(false);
function shareLink(entry: FileEntry): void {
  linkEntry.value = entry;
  linkOpen.value = true;
}
const contextMenu = ref<InstanceType<typeof ResourceContextMenu> | null>(null);
const fileMenu = useFileContextMenu(
  () => props.connectionId,
  () => ({
    open: (entry) => void openEntry(entry),
    download: routes.download.value
      ? (entry) => transfers.download(entry)
      : undefined,
    rename: routes.canRename.value
      ? (entry) => void actions.renameFromList(entry)
      : undefined,
    remove: routes.canBulkDelete.value
      ? (entry) => void actions.deleteFromList(entry)
      : undefined,
    properties: (entry) => void actions.propertiesFromList(entry),
    shareLink: routes.link.value ? shareLink : undefined,
    copyPath: (entry) =>
      void copyText(entry.path).then(
        () => feedback.notifySuccess("Path copied."),
        (e) => feedback.notifyError(e),
      ),
  }),
);

function onEntryContext(event: Event, entry: FileEntry): void {
  fileMenu.build(entry);
  if (event instanceof KeyboardEvent)
    contextMenu.value?.openAt(event.currentTarget as HTMLElement);
  else contextMenu.value?.showAt(event);
}

function archiveSelected(): void {
  void transfers.downloadArchive(selection.entries.value.map((e) => e.path));
}

const drop = usePaneDrop({
  routes,
  actions,
  cwd,
  scopeKey: () => `${props.connectionId}|${props.source?.routeId ?? ""}`,
  urlFor: preview.urlFor,
  peerCwd: () => props.peer?.cwd,
  selectedPaths: () => selection.entries.value.map((e) => e.path),
  focusList: () => body.value?.focusActive(),
});

watch(
  () => [props.connectionId, props.source?.routeId, startPath.value],
  async () => {
    await streamControls.load();
    await nav.restart(startPath.value);
  },
  { immediate: true },
);

const end = computed<FileBrowserEnd>(() => ({
  connectionId: props.connectionId,
  listing: props.source?.routeId ?? "",
  params: routes.baseParams(),
}));

// The other pane browses another connection: the server copies the bytes
// across, so reading here is enough to copy, and deleting too to move.
const crossPeer = computed(
  () => !!props.peer && props.peer.end.connectionId !== props.connectionId,
);
const canCopyToPeer = computed(() =>
  crossPeer.value ? !!routes.download.value : routes.canCopy.value,
);
const canMoveToPeer = computed(() =>
  crossPeer.value
    ? !!routes.download.value && routes.canBulkDelete.value
    : routes.canMove.value,
);
const transferStore = useTransferStore();

function toPeer(mode: "move" | "copy"): void {
  const peer = props.peer;
  if (!peer || !crossPeer.value) {
    void drop.toPeer(mode);
    return;
  }
  const entries = selection.entries.value;
  if (!entries.length) return;
  transferStore.crossTransfer(
    {
      mode,
      source: end.value,
      items: entries.map((e) => ({
        path: e.path,
        isDir: e.isDir,
        size: e.size,
      })),
      target: peer.end,
      folder: peer.cwd,
    },
    entries.length === 1 ? entries[0]!.name : `${entries.length} items`,
    "checked",
  );
  selection.clear();
  body.value?.focusActive();
}

defineExpose({
  cwd,
  end,
  refresh,
  editPath,
  focusList: () => body.value?.focusActive(),
});
</script>

<template>
  <div
    ref="panelEl"
    class="relative flex h-full min-w-0 flex-col"
    @keydown="onPanelKeydown"
    @focusin="
      locationCommand.focused();
      emit('focus');
    "
  >
    <FileDropOverlay
      :active="uploads.dropActive.value"
      :cwd="cwd"
      :folders="transfers.canUploadFolders.value"
    />

    <FileCrumbs
      ref="crumbs"
      :path="cwd"
      :root-label="listing.rootLabel.value"
      @navigate="nav.go"
    >
      <template #leading>
        <FileNavigation
          :can-back="history.canGoBack.value"
          :can-forward="history.canGoForward.value"
          :can-up="cwd !== '/'"
          :bookmarked="history.bookmarked.value"
          :bookmarks="history.bookmarkedFolders.value"
          :recent="history.recentFolders.value"
          @back="nav.back"
          @forward="nav.forward"
          @up="nav.up"
          @bookmark="history.toggleBookmark()"
          @navigate="nav.go"
        />
        <FileControls
          :controls="controls"
          :stream-controls="streamControls"
          @change="onControlChange"
        />
      </template>
    </FileCrumbs>

    <FileToolbar
      v-model:view-mode="viewMode"
      v-model:filter="view.filter.value"
      v-model:sort-key="view.sortKey.value"
      v-model:sort-dir="view.sortDir.value"
      v-model:show-hidden="view.showHidden.value"
      v-model:preview="previewEnabled"
      :can-preview="!narrow && viewMode === 'split'"
      :dual="props.dual"
      :can-upload="routes.canUpload.value"
      :can-upload-folder="transfers.canUploadFolders.value"
      :can-mkdir="routes.canMkdir.value"
      :can-rename="actions.canRename.value"
      :can-delete="actions.canDelete.value"
      :can-show-rename="routes.canRename.value"
      :can-show-delete="
        routes.canBulkDelete.value &&
        !(routes.selectable.value && selection.hasSelection.value)
      "
      :can-download="canDownload"
      :can-search="routes.canSearch.value"
      :multiple-upload="transfers.multipleUpload.value"
      :upload-title="transfers.uploadTitle.value"
      :upload-field-name="transfers.uploadFieldName.value"
      :mutating="mutating"
      :loading="listing.loading.value || listing.refreshing.value"
      :status-label="statusLabel"
      :hidden-count="view.hiddenCount.value"
      :blocked-reason="routes.blockedReason.value"
      @upload="uploads.upload"
      @upload-folder="uploads.pickFolder"
      @mkdir="actions.mkdirOpen.value = true"
      @rename="actions.renameOpen.value = true"
      @delete="actions.deleteOpen.value = true"
      @download="downloadSelected"
      @refresh="nav.go(cwd)"
      @search="searchNav.start"
      @toggle-dual="emit('toggle-dual')"
    >
      <FileFollowShell
        v-if="shell.reported.value"
        v-model="shellFollowing"
        :folder="shell.folder.value"
        :remote-host="shell.remoteHost.value"
      />
    </FileToolbar>

    <FileFollowPaused
      :host="shell.following.value ? shell.remoteHost.value : null"
    />

    <div
      v-if="shell.hint.value"
      class="shrink-0 border-b border-surface-200 px-3 py-2 dark:border-surface-800"
      data-test="follow-shell-hint"
    >
      <AppAlert
        title="The terminal reports its folder"
        closable
        @close="shell.dismissHint"
      >
        Turn on Follow terminal to keep Files in the same folder as your shell.
      </AppAlert>
    </div>

    <FileAlerts
      v-model:upload-warning="transfers.warning.value"
      v-model:delete-failures="actions.deleteFailures.value"
      :delete-attempted="actions.deleteAttempted.value"
    />

    <FileSelectionBar
      v-if="
        !search.active.value &&
        routes.selectable.value &&
        selection.hasSelection.value
      "
      :count="selection.count.value"
      :all-selected="selection.allSelected.value"
      :some-selected="selection.hasSelection.value"
      :can-move="routes.canMove.value"
      :can-copy="routes.canCopy.value"
      :can-move-to-peer="canMoveToPeer"
      :can-copy-to-peer="canCopyToPeer"
      :can-chmod="routes.canChmod.value"
      :can-archive="routes.canArchive.value"
      :can-delete="routes.canBulkDelete.value"
      :peer-path="props.peer?.cwd"
      :busy="mutating"
      @toggle-all="selection.toggleAll"
      @clear="selection.clear"
      @move="actions.beginFileOperation(FileOperation.Move, routes.move.value)"
      @copy="actions.beginFileOperation(FileOperation.Copy, routes.copy.value)"
      @move-to-peer="toPeer('move')"
      @copy-to-peer="toPeer('copy')"
      @chmod="actions.chmodOpen.value = true"
      @archive="archiveSelected"
      @delete="actions.bulkDeleteOpen.value = true"
    />

    <FileSearchResults
      v-if="search.active.value"
      class="min-h-0 flex-1"
      :term="search.term.value"
      :root="search.root.value"
      :running="search.running.value"
      :error="search.error.value"
      :result="search.result.value"
      @open="searchNav.open"
      @reveal="searchNav.reveal"
      @cancel="search.cancel"
      @close="searchNav.close"
      @retry="searchNav.start(search.term.value)"
    />

    <FileSplitView
      v-else-if="viewMode === 'split'"
      ref="body"
      v-model:sizes="splitSizes"
      :listing="listing"
      :view="view"
      :selection="selection"
      :routes="routes"
      :preview="preview"
      :feedback="feedback"
      :preview-shown="previewShown"
      :drag-scope="drop.dragScope.value"
      :download-url="drop.downloadUrl"
      @select="guardedSelectEntry"
      @open="openEntry"
      @retry="nav.go(cwd)"
      @up="nav.up"
      @rename="actions.renameFromList"
      @delete="actions.deleteFromList"
      @context="onEntryContext"
      @move-into="(paths, folder) => actions.moveInto(paths, folder)"
      @list-drop="drop.onListDrop"
      @close-preview="closePreview"
      @retry-preview="preview.select(selected!)"
      @download="downloadSelected"
    />

    <FileEntryGrid
      v-else
      class="min-h-0 flex-1"
      :entries="view.filtered.value"
      :selected-path="selected?.path"
      :loading="listing.loading.value"
      :error="listing.error.value"
      :empty-text="view.emptyText.value"
      :selectable="routes.selectable.value"
      :selected-paths="selection.paths.value"
      :has-more="listing.canLoadMore.value"
      :can-upload="routes.canUpload.value"
      :thumbnail-url="drop.downloadUrl"
      @select="guardedSelectEntry"
      @open="openEntry"
      @retry="nav.go(cwd)"
      @toggle="selection.toggle"
      @load-more="listing.loadMore"
    />

    <FileStatusBar
      v-if="
        !search.active.value &&
        !listing.loading.value &&
        (entries.length || listing.hasMore.value)
      "
      :label="listing.countLabel.value"
      :size="stats.shownSize.value"
      :selection="stats.selectionLabel.value"
      :capped="listing.capped.value"
      :has-more="listing.hasMore.value"
      :can-load-more="listing.canLoadMore.value"
      :loading-more="listing.loadingMore.value"
      @load-more="listing.loadMore"
    >
      <span v-if="view.hiddenCount.value" class="min-w-0 truncate">
        · {{ view.hiddenCount.value }} hidden
      </span>
    </FileStatusBar>

    <FileTransferTray :connection-id="props.connectionId" />

    <ResourceContextMenu
      ref="contextMenu"
      :connection-id="props.connectionId"
      :menu="fileMenu.menu"
      :model="fileMenu.items.value"
    />

    <FileLinkDialog
      v-if="linkEntry"
      v-model:visible="linkOpen"
      :connection-id="props.connectionId"
      :routes="routes"
      :entry="linkEntry"
      :feedback="feedback"
    />

    <FileBrowserDialogs
      v-model:preview-open="previewOpen"
      :connection-id="props.connectionId"
      :source="props.source"
      :actions="actions"
      :routes="routes"
      :selection="selection"
      :preview="preview"
      :feedback="feedback"
      :transfer-feedback="uploads.conflicts"
      :sibling-names="entries.map((e) => e.name)"
      @retry-preview="selected && guardedSelectEntry(selected)"
      @download="downloadSelected"
      @operation-complete="refresh"
    />
    <PrivilegedSaveDialog
      :save="privilegedSave"
      :connection-id="props.connectionId"
      :resource="props.resource ?? null"
      :record="props.record ?? null"
    />
  </div>
</template>
