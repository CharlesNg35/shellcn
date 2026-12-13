<script setup lang="ts">
import { computed, nextTick, ref, watch } from "vue";
import { useDropZone, useElementSize, useLocalStorage } from "@vueuse/core";
import Dialog from "primevue/dialog";
import type { FileUploadUploaderEvent } from "primevue/fileupload";
import Select from "primevue/select";
import Splitter from "primevue/splitter";
import SplitterPanel from "primevue/splitterpanel";
import { fetchPage } from "@/api/dataSource";
import {
  FileOperation,
  type FileBrowserConfig,
  type FileEntry,
} from "@/types/projection";
import type { PanelProps } from "../core/types";
import AppAlert from "@/components/AppAlert.vue";
import AppIcon from "@/components/AppIcon.vue";
import FileChmodDialog from "./FileChmodDialog.vue";
import FileConfirmDialog from "./FileConfirmDialog.vue";
import FileCrumbs from "./FileCrumbs.vue";
import FileEntryGrid from "./FileEntryGrid.vue";
import FileEntryList from "./FileEntryList.vue";
import FileNameDialog from "./FileNameDialog.vue";
import FileOperationDialog from "./FileOperationDialog.vue";
import FilePane from "./FilePane.vue";
import FileSelectionBar from "./FileSelectionBar.vue";
import FileStatusBar from "./FileStatusBar.vue";
import FileToolbar from "./FileToolbar.vue";
import { useConnectionInvalidationRefresh } from "../shared/useConnectionInvalidationRefresh";
import { useStreamControls } from "../shared/useStreamControls";
import { dialogRoot } from "@/primevue/preset";
import {
  PAGE_SIZE,
  useDirectoryListing,
  type FileListPage,
} from "./composables/useDirectoryListing";
import { useFileFeedback } from "./composables/useFileFeedback";
import {
  useFileMutations,
  type BulkDeleteFailure,
} from "./composables/useFileMutations";
import { useFilePreview } from "./composables/useFilePreview";
import { useFileRoutes } from "./composables/useFileRoutes";
import { useFileSelection } from "./composables/useFileSelection";
import { useFileTransfers } from "./composables/useFileTransfers";
import { useFileView } from "./composables/useFileView";
import { octalMode } from "./fileTypes";

const props = defineProps<PanelProps>();

const controls = computed(
  () => (props.config as FileBrowserConfig | undefined)?.controls ?? [],
);
const {
  values: controlValues,
  options: controlOptions,
  load: loadControls,
  visible: controlVisible,
  hasVisible: hasVisibleControls,
} = useStreamControls(props.connectionId, controls, {
  resource: props.resource,
  record: props.record,
});

const routes = useFileRoutes(props, controlValues);
const feedback = useFileFeedback();
const { mutating, operation } = feedback;
const connectionId = () => props.connectionId;
const startPath = computed(
  () => props.source?.params?.[routes.pathParam.value] ?? ".",
);

const preview = useFilePreview({
  connectionId,
  routes,
  feedback,
  afterSave: async (entry) => {
    await listing.load(listing.cwd.value);
    const updated = listing.entries.value.find((e) => e.path === entry.path);
    if (updated) await preview.select(updated);
  },
});
const { selected, confirmBeforeDiscard } = preview;

const listing = useDirectoryListing({
  initialPath: startPath.value,
  fetchPage: (path, cursor) =>
    fetchPage<FileEntry>(
      props.connectionId,
      { routeId: props.source!.routeId, params: routes.params(path) },
      routes.ctx.value,
      { cursor, limit: PAGE_SIZE },
    ) as Promise<FileListPage>,
  onReset: () => {
    transfers.warning.value = "";
    preview.reset();
    selection.clear();
    view.filter.value = "";
  },
  onError: feedback.notifyError,
});
const { cwd, entries } = listing;

const view = useFileView(entries);
const selection = useFileSelection(view.filtered);

// Reloads the current folder after an operation, keeping filter, selection
// and scroll; the preview closes only if its file is gone.
async function refresh(): Promise<void> {
  if (!props.source) return;
  await listing.load(cwd.value, true);
  const open = selected.value;
  if (open && !entries.value.some((e) => e.path === open.path)) preview.reset();
}

async function loadList(path: string): Promise<void> {
  if (!props.source) return;
  await listing.load(path);
}

const transfers = useFileTransfers({
  connectionId,
  routes,
  feedback,
  cwd: () => cwd.value,
  afterUpload: refresh,
});
const mutations = useFileMutations({
  connectionId,
  routes,
  feedback,
  cwd: () => cwd.value,
  refresh,
});

const mkdirOpen = ref(false);
const renameOpen = ref(false);
const deleteOpen = ref(false);
const chmodOpen = ref(false);
const bulkDeleteOpen = ref(false);
const operationOpen = ref(false);
const previewOpen = ref(false);
const fileOperation = ref<FileOperation>(FileOperation.Copy);
const fileOperationRouteId = ref("");
const destPath = ref("");
const viewMode = ref<"split" | "grid">("split");
const deleteFailures = ref<BulkDeleteFailure[]>([]);
const deleteAttempted = ref(0);

const chmodInitialMode = computed(() => {
  const modes = new Set(selection.entries.value.map((e) => octalMode(e.mode)));
  if (modes.size === 1) {
    const [only] = modes;
    if (only) return only;
  }
  if (modes.size > 1) return "";
  return selection.entries.value.some((e) => e.isDir) ? "0755" : "0644";
});
const selectionFolders = computed(
  () => selection.entries.value.filter((e) => e.isDir).length,
);

const canRename = computed(
  () =>
    routes.writable.value &&
    Boolean(routes.rename.value) &&
    Boolean(selected.value),
);
const canDelete = computed(
  () =>
    routes.writable.value &&
    Boolean(routes.remove.value) &&
    Boolean(selected.value),
);

const panelEl = ref<HTMLElement | null>(null);
const { isOverDropZone } = useDropZone(panelEl, {
  onDrop: (files) => {
    if (files?.length && routes.canUpload.value) void transfers.upload(files);
  },
  multiple: transfers.multipleUpload.value,
});
const dropActive = computed(
  () => isOverDropZone.value && routes.canUpload.value,
);

// A narrow panel drops the preview pane, so opening a file falls back to the
// preview dialog.
const { width: panelWidth } = useElementSize(panelEl);
const splitSizes = useLocalStorage<number[]>("shellcn.files.split", [30, 70]);
const splitPreviewHidden = computed(
  () => panelWidth.value > 0 && panelWidth.value < 672,
);

const statusLabel = computed(() => {
  if (transfers.progress.value) return `Uploading ${transfers.label.value}`;
  if (operation.value === "save") return "Saving file";
  if (operation.value === "mkdir") return "Creating folder";
  if (operation.value === "rename") return "Renaming item";
  if (operation.value === "delete") return "Deleting item";
  return "";
});

function onControlChange(): void {
  void confirmBeforeDiscard(() => {
    cwd.value = startPath.value;
    return loadList(startPath.value);
  });
}

async function guardedSelectEntry(entry: FileEntry): Promise<void> {
  await confirmBeforeDiscard(() => preview.select(entry));
}

// With the preview pane collapsed a plain selection would show nothing, so
// it opens the preview dialog instead.
function selectEntry(entry: FileEntry): Promise<void> {
  return splitPreviewHidden.value
    ? openEntry(entry)
    : guardedSelectEntry(entry);
}

async function guardedLoadList(path: string): Promise<void> {
  await confirmBeforeDiscard(() => loadList(path));
}

async function goUp(): Promise<void> {
  if (cwd.value === "/") return;
  const left = cwd.value.replace(/\/+$/, "");
  const parent = left.slice(0, left.lastIndexOf("/")) || "/";
  await confirmBeforeDiscard(async () => {
    await loadList(parent);
    entryList.value?.focusEntry(left);
  });
}

function selectRange(paths: string[]): void {
  selection.select([...new Set([...selection.paths.value, ...paths])]);
}

function selectAllVisible(): void {
  selection.select(view.filtered.value.map((e) => e.path));
}

const entryList = ref<InstanceType<typeof FileEntryList> | null>(null);

async function openEntry(entry: FileEntry): Promise<void> {
  await confirmBeforeDiscard(async () => {
    if (entry.isDir) {
      await loadList(entry.path);
      entryList.value?.focusEntry();
      return;
    }
    await preview.select(entry);
    if (viewMode.value === "grid" || splitPreviewHidden.value)
      previewOpen.value = true;
  });
}

useConnectionInvalidationRefresh({
  connectionId: () => props.connectionId,
  refresh,
  canRefresh: () =>
    !preview.dirty.value &&
    !mutating.value &&
    !mkdirOpen.value &&
    !renameOpen.value &&
    !deleteOpen.value &&
    !chmodOpen.value &&
    !bulkDeleteOpen.value &&
    !operationOpen.value,
});

function upload(event: FileUploadUploaderEvent): void {
  const files = Array.isArray(event.files) ? event.files : [event.files];
  void transfers.upload(files);
}

async function createFolder(name: string): Promise<void> {
  if (await mutations.mkdir(name)) mkdirOpen.value = false;
}

async function renameSelected(name: string): Promise<void> {
  const entry = selected.value;
  if (entry && (await mutations.rename(entry, name))) renameOpen.value = false;
}

async function deleteSelected(): Promise<void> {
  const entry = selected.value;
  if (entry && (await mutations.remove(entry))) deleteOpen.value = false;
}

// F2 and Delete in the list act on the focused row, or on the whole checked
// selection when that row is part of it. Once the dialog closes, focus goes
// back to the list (the next row when the focused one was deleted).
let refocusList = false;
watch(
  () => renameOpen.value || deleteOpen.value || bulkDeleteOpen.value,
  async (open) => {
    if (open || !refocusList) return;
    refocusList = false;
    await nextTick();
    entryList.value?.focusActive();
  },
);

async function renameFromList(entry: FileEntry): Promise<void> {
  if (selected.value?.path !== entry.path) await guardedSelectEntry(entry);
  if (selected.value?.path === entry.path && canRename.value) {
    refocusList = true;
    renameOpen.value = true;
  }
}

async function deleteFromList(entry: FileEntry): Promise<void> {
  if (
    selection.paths.value.size > 1 &&
    selection.paths.value.has(entry.path) &&
    routes.canBulkDelete.value
  ) {
    refocusList = true;
    bulkDeleteOpen.value = true;
    return;
  }
  if (selected.value?.path !== entry.path) await guardedSelectEntry(entry);
  if (selected.value?.path === entry.path && canDelete.value) {
    refocusList = true;
    deleteOpen.value = true;
  }
}

async function bulkDelete(): Promise<void> {
  const list = selection.entries.value;
  const result = await mutations.removeMany(list);
  if (!result) return;
  bulkDeleteOpen.value = false;
  deleteAttempted.value = list.length;
  deleteFailures.value = result.failed;
  selection.select(result.failed.map((f) => f.entry.path));
}

async function bulkChmod(mode: string): Promise<void> {
  const paths = selection.entries.value.map((e) => e.path);
  if (await mutations.chmod(paths, mode)) chmodOpen.value = false;
}

function beginFileOperation(
  kind: FileOperation,
  routeId: string | undefined,
): void {
  if (!routeId) return;
  destPath.value = cwd.value;
  fileOperation.value = kind;
  fileOperationRouteId.value = routeId;
  operationOpen.value = true;
}

function archiveSelected(): void {
  void transfers.downloadArchive(selection.entries.value.map((e) => e.path));
}

function onFileOperationComplete(): void {
  void refresh();
}

async function retryContent(): Promise<void> {
  if (selected.value) await guardedSelectEntry(selected.value);
}

watch(
  () => [props.connectionId, props.source?.routeId, startPath.value],
  async () => {
    await loadControls();
    await loadList(startPath.value);
  },
  { immediate: true },
);
</script>

<template>
  <div ref="panelEl" class="relative flex h-full flex-col">
    <div
      v-if="dropActive"
      role="status"
      :aria-label="`Drop files to upload to ${cwd}`"
      class="pointer-events-none absolute inset-0 z-10 m-2 flex flex-col items-center justify-center gap-2 rounded-lg border-2 border-dashed border-primary-400 bg-primary-50/80 text-primary-700 dark:border-primary-500 dark:bg-primary-950/70 dark:text-primary-200"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'upload-cloud' }" :size="32" />
      <p class="text-sm font-medium">Drop files to upload here</p>
      <p class="text-xs opacity-80">{{ cwd }}</p>
    </div>
    <p class="sr-only" role="status" aria-live="polite">
      {{ dropActive ? `Drop files to upload to ${cwd}` : "" }}
    </p>

    <FileCrumbs :path="cwd" @navigate="guardedLoadList">
      <template #leading>
        <template v-for="ctrl in controls" :key="ctrl.param">
          <div v-if="controlVisible(ctrl.param)" class="w-36 shrink-0">
            <Select
              v-model="controlValues[ctrl.param]"
              :options="controlOptions[ctrl.param] ?? []"
              option-label="label"
              option-value="value"
              :placeholder="ctrl.label"
              :aria-label="ctrl.label"
              size="small"
              @change="onControlChange"
            />
          </div>
        </template>
        <span
          v-if="hasVisibleControls"
          class="mx-1 h-5 w-px shrink-0 bg-surface-200 dark:bg-surface-800"
          aria-hidden="true"
        />
      </template>
    </FileCrumbs>

    <FileToolbar
      v-model:view-mode="viewMode"
      v-model:filter="view.filter.value"
      v-model:sort-key="view.sortKey.value"
      v-model:sort-dir="view.sortDir.value"
      :can-upload="routes.canUpload.value"
      :can-mkdir="routes.canMkdir.value"
      :can-rename="canRename"
      :can-delete="canDelete"
      :can-show-rename="routes.writable.value && Boolean(routes.rename.value)"
      :can-show-delete="
        routes.writable.value &&
        Boolean(routes.remove.value) &&
        !(routes.selectable.value && selection.hasSelection.value)
      "
      :download-href="preview.downloadHref.value"
      :download-name="selected?.name"
      :multiple-upload="transfers.multipleUpload.value"
      :max-upload-bytes="transfers.maxUploadBytes.value"
      :upload-field-name="transfers.uploadFieldName.value"
      :mutating="mutating"
      :loading="listing.loading.value"
      :status-label="statusLabel"
      :upload-progress="transfers.progress.value"
      @upload="upload"
      @mkdir="mkdirOpen = true"
      @rename="renameOpen = true"
      @delete="deleteOpen = true"
      @refresh="guardedLoadList(cwd)"
      @cancel-upload="transfers.cancelUpload"
    />

    <div
      v-if="transfers.warning.value"
      class="shrink-0 border-b border-surface-200 px-3 py-2 dark:border-surface-800"
    >
      <AppAlert
        tone="warning"
        title="Upload blocked"
        closable
        @close="transfers.warning.value = ''"
      >
        {{ transfers.warning.value }}
      </AppAlert>
    </div>

    <div
      v-if="deleteFailures.length"
      class="shrink-0 border-b border-surface-200 px-3 py-2 dark:border-surface-800"
    >
      <AppAlert
        tone="danger"
        :title="`Deleted ${deleteAttempted - deleteFailures.length} of ${deleteAttempted}`"
        closable
        @close="deleteFailures = []"
      >
        <p>The items that could not be deleted are still selected.</p>
        <ul class="mt-1 list-disc pl-5">
          <li v-for="failure in deleteFailures" :key="failure.entry.path">
            <span class="font-medium">{{ failure.entry.name }}</span
            >:
            {{ failure.message }}
          </li>
        </ul>
      </AppAlert>
    </div>

    <FileSelectionBar
      v-if="routes.selectable.value && selection.hasSelection.value"
      :count="selection.count.value"
      :all-selected="selection.allSelected.value"
      :some-selected="selection.hasSelection.value"
      :can-move="routes.canMove.value"
      :can-copy="routes.canCopy.value"
      :can-chmod="routes.canChmod.value"
      :can-archive="routes.canArchive.value"
      :can-delete="routes.canBulkDelete.value"
      :busy="mutating"
      @toggle-all="selection.toggleAll"
      @clear="selection.clear"
      @move="beginFileOperation(FileOperation.Move, routes.move.value)"
      @copy="beginFileOperation(FileOperation.Copy, routes.copy.value)"
      @chmod="chmodOpen = true"
      @archive="archiveSelected"
      @delete="bulkDeleteOpen = true"
    />

    <template v-if="viewMode === 'split'">
      <div
        v-if="splitPreviewHidden"
        class="min-h-0 flex-1 bg-surface-50/40 dark:bg-surface-950/30"
      >
        <FileEntryList
          ref="entryList"
          :entries="view.filtered.value"
          :selected-path="selected?.path"
          :loading="listing.loading.value"
          :error="listing.error.value"
          :empty-text="view.emptyText.value"
          :selectable="routes.selectable.value"
          :selected-paths="selection.paths.value"
          :has-more="listing.canLoadMore.value"
          :can-upload="routes.canUpload.value"
          @select="selectEntry"
          @open="openEntry"
          @retry="guardedLoadList(cwd)"
          @toggle="selection.toggle"
          @load-more="listing.loadMore"
          @up="goUp"
          @select-range="selectRange"
          @select-all="selectAllVisible"
          @rename="renameFromList"
          @delete="deleteFromList"
        />
      </div>
      <Splitter
        v-else
        class="min-h-0 flex-1"
        :gutter-size="4"
        @resizeend="splitSizes = $event.sizes"
      >
        <SplitterPanel
          :size="splitSizes[0]"
          :min-size="15"
          class="bg-surface-50/40 dark:bg-surface-950/30"
        >
          <FileEntryList
            ref="entryList"
            :entries="view.filtered.value"
            :selected-path="selected?.path"
            :loading="listing.loading.value"
            :error="listing.error.value"
            :empty-text="view.emptyText.value"
            :selectable="routes.selectable.value"
            :selected-paths="selection.paths.value"
            :has-more="listing.canLoadMore.value"
            :can-upload="routes.canUpload.value"
            @select="selectEntry"
            @open="openEntry"
            @retry="guardedLoadList(cwd)"
            @toggle="selection.toggle"
            @load-more="listing.loadMore"
            @up="goUp"
            @select-range="selectRange"
            @select-all="selectAllVisible"
            @rename="renameFromList"
            @delete="deleteFromList"
          />
        </SplitterPanel>
        <SplitterPanel :size="splitSizes[1]" :min-size="30" class="min-w-0">
          <FilePane
            v-model:edit-content="preview.editContent.value"
            :selected="selected"
            :content="preview.content.value"
            :can-edit="preview.canEdit.value"
            :stream-src="preview.streamSrc.value"
            :language="preview.language.value"
            :loading="preview.loading.value"
            :error="preview.error.value"
            :mutating="mutating"
            :saving="operation === 'save'"
            :dirty="preview.dirty.value"
            :download-href="preview.downloadHref.value"
            @save="preview.save"
            @retry="retryContent"
          />
        </SplitterPanel>
      </Splitter>
    </template>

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
      @select="guardedSelectEntry"
      @open="openEntry"
      @retry="guardedLoadList(cwd)"
      @toggle="selection.toggle"
      @load-more="listing.loadMore"
    />

    <FileStatusBar
      v-if="!listing.loading.value && (entries.length || listing.hasMore.value)"
      :label="listing.countLabel.value"
      :capped="listing.capped.value"
      :has-more="listing.hasMore.value"
      :can-load-more="listing.canLoadMore.value"
      :loading-more="listing.loadingMore.value"
      @load-more="listing.loadMore"
    />

    <Dialog
      v-model:visible="previewOpen"
      modal
      :header="selected?.name ?? 'Preview'"
      :pt="{
        root: dialogRoot('max-w-5xl'),
        content: 'min-h-0 overflow-hidden p-0',
      }"
    >
      <div class="h-[70vh] min-h-0">
        <FilePane
          v-model:edit-content="preview.editContent.value"
          :selected="selected"
          :content="preview.content.value"
          :can-edit="preview.canEdit.value"
          :stream-src="preview.streamSrc.value"
          :language="preview.language.value"
          :loading="preview.loading.value"
          :error="preview.error.value"
          :mutating="mutating"
          :saving="operation === 'save'"
          :dirty="preview.dirty.value"
          :download-href="preview.downloadHref.value"
          @save="preview.save"
          @retry="retryContent"
        />
      </div>
    </Dialog>

    <FileNameDialog
      v-model:visible="mkdirOpen"
      header="New Folder"
      submit-label="Create"
      placeholder="Folder name"
      :busy="operation === 'mkdir'"
      @submit="createFolder"
    />

    <FileNameDialog
      v-model:visible="renameOpen"
      header="Rename"
      submit-label="Rename"
      placeholder="Name"
      select-on-focus
      :initial="selected?.name ?? ''"
      :busy="operation === 'rename'"
      @submit="renameSelected"
    />

    <FileConfirmDialog
      v-model:visible="deleteOpen"
      header="Delete"
      :busy="operation === 'delete'"
      @confirm="deleteSelected"
    >
      <template v-if="selected?.isDir">
        Delete the folder <strong>{{ selected.name }}</strong> and everything
        inside it? This cannot be undone.
      </template>
      <template v-else>
        Delete <strong>{{ selected?.name }}</strong
        >? This cannot be undone.
      </template>
    </FileConfirmDialog>

    <FileChmodDialog
      v-model:visible="chmodOpen"
      :count="selection.count.value"
      :initial-mode="chmodInitialMode"
      :has-folders="selectionFolders > 0"
      :busy="operation === 'chmod'"
      @apply="bulkChmod"
    />

    <FileConfirmDialog
      v-model:visible="bulkDeleteOpen"
      header="Delete selection"
      :busy="operation === 'delete'"
      @confirm="bulkDelete"
    >
      Delete {{ selection.count.value }}
      {{ selection.count.value === 1 ? "item" : "items" }}?
      <template v-if="selectionFolders">
        {{
          selectionFolders === 1
            ? "The selected folder is deleted with everything inside it."
            : `The ${selectionFolders} selected folders are deleted with everything inside them.`
        }}
      </template>
      This cannot be undone.
    </FileConfirmDialog>

    <FileConfirmDialog
      :visible="Boolean(transfers.conflict.value)"
      header="Replace existing files?"
      confirm-label="Replace"
      @update:visible="(open) => !open && (transfers.conflict.value = null)"
      @confirm="transfers.replaceExisting"
    >
      {{ transfers.conflict.value?.message }}. Uploading replaces the existing
      {{ transfers.conflict.value?.files.length === 1 ? "file" : "files" }}.
    </FileConfirmDialog>

    <FileOperationDialog
      v-if="operationOpen && fileOperationRouteId"
      v-model:visible="operationOpen"
      :connection-id="props.connectionId"
      :ctx="routes.ctx.value"
      :route-id="fileOperationRouteId"
      :operation="fileOperation"
      :paths="selection.entries.value.map((entry) => entry.path)"
      :default-destination="destPath"
      :folder-source="props.source"
      :path-param="routes.pathParam.value"
      @complete="onFileOperationComplete"
    />
  </div>
</template>
