<script setup lang="ts">
import { ref } from "vue";
import Splitter from "primevue/splitter";
import SplitterPanel from "primevue/splitterpanel";
import type { FileEntry } from "@/types/projection";
import FileEntryList from "./FileEntryList.vue";
import FilePreviewPane from "./FilePreviewPane.vue";
import type { useDirectoryListing } from "./composables/useDirectoryListing";
import type { FileFeedback } from "./composables/useFileFeedback";
import type { useFilePreview } from "./composables/useFilePreview";
import type { useFileRoutes } from "./composables/useFileRoutes";
import type { useFileSelection } from "./composables/useFileSelection";
import type { useFileView } from "./composables/useFileView";

const props = defineProps<{
  listing: ReturnType<typeof useDirectoryListing>;
  view: ReturnType<typeof useFileView>;
  selection: ReturnType<typeof useFileSelection>;
  routes: ReturnType<typeof useFileRoutes>;
  preview: ReturnType<typeof useFilePreview>;
  feedback: FileFeedback;
  previewShown: boolean;
  dragScope: string;
  downloadUrl: (entry: FileEntry) => string | undefined;
}>();
const sizes = defineModel<number[]>("sizes", { required: true });
const emit = defineEmits<{
  select: [entry: FileEntry];
  open: [entry: FileEntry];
  retry: [];
  up: [];
  rename: [entry: FileEntry];
  delete: [entry: FileEntry];
  context: [event: Event, entry: FileEntry];
  "move-into": [paths: string[], folder: string];
  "list-drop": [event: DragEvent];
  "close-preview": [];
  "retry-preview": [];
  download: [];
}>();

const list = ref<InstanceType<typeof FileEntryList> | null>(null);
defineExpose({
  focusEntry: (path?: string) => list.value?.focusEntry(path),
  focusActive: () => list.value?.focusActive(),
});

const { listing, view, selection, routes } = props;

function selectRange(paths: string[]): void {
  selection.select([...new Set([...selection.paths.value, ...paths])]);
}

function selectAllVisible(): void {
  selection.select(view.filtered.value.map((e) => e.path));
}

function onDragOver(event: DragEvent): void {
  if (
    routes.canMove.value &&
    event.dataTransfer?.types.includes("application/x-shellcn-files")
  )
    event.preventDefault();
}
</script>

<template>
  <Splitter
    class="min-h-0 flex-1"
    :class="previewShown ? '' : '[&>[data-pc-section=gutter]]:hidden'"
    :gutter-size="4"
    @resizeend="previewShown && (sizes = $event.sizes)"
  >
    <SplitterPanel
      :size="previewShown ? sizes[0] : 100"
      :min-size="30"
      class="min-w-0 bg-surface-50/40 dark:bg-surface-950/30"
      @dragover="onDragOver"
      @drop="emit('list-drop', $event)"
    >
      <FileEntryList
        ref="list"
        :entries="view.filtered.value"
        :selected-path="preview.selected.value?.path"
        :loading="listing.loading.value"
        :error="listing.error.value"
        :empty-text="view.emptyText.value"
        :selectable="routes.selectable.value"
        :selected-paths="selection.paths.value"
        :all-selected="selection.allSelected.value"
        :some-selected="selection.hasSelection.value"
        :has-more="listing.canLoadMore.value"
        :can-upload="routes.canUpload.value"
        :sort-key="view.sortKey.value"
        :sort-dir="view.sortDir.value"
        :download-url="downloadUrl"
        :can-move="routes.canMove.value"
        :drag-scope="dragScope"
        @select="emit('select', $event)"
        @open="emit('open', $event)"
        @retry="emit('retry')"
        @toggle="selection.toggle"
        @toggle-all="selection.toggleAll"
        @load-more="listing.loadMore"
        @up="emit('up')"
        @select-range="selectRange"
        @select-all="selectAllVisible"
        @rename="emit('rename', $event)"
        @delete="emit('delete', $event)"
        @sort="view.sortBy"
        @context="(event, entry) => emit('context', event, entry)"
        @move-into="(paths, folder) => emit('move-into', paths, folder.path)"
      />
    </SplitterPanel>
    <SplitterPanel
      :size="previewShown ? sizes[1] : 0"
      :min-size="20"
      class="min-w-0"
      :class="previewShown ? '' : 'hidden'"
    >
      <FilePreviewPane
        v-if="previewShown"
        :preview="preview"
        :feedback="feedback"
        closable
        @retry="emit('retry-preview')"
        @download="emit('download')"
        @close="emit('close-preview')"
      />
    </SplitterPanel>
  </Splitter>
</template>
