<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import Dialog from "primevue/dialog";
import type { DataSource } from "@/types/projection";
import { routeURL } from "@/api/dataSource";
import { dialogRoot } from "@/primevue/preset";
import FileChmodDialog from "./FileChmodDialog.vue";
import FileConfirmDialog from "./FileConfirmDialog.vue";
import FileNameDialog from "./FileNameDialog.vue";
import FileOperationDialog from "./FileOperationDialog.vue";
import FilePreviewPane from "./FilePreviewPane.vue";
import FilePropertiesDialog from "./FilePropertiesDialog.vue";
import type { FileActions } from "./composables/useFileActions";
import type { FileFeedback } from "./composables/useFileFeedback";
import type { useFilePreview } from "./composables/useFilePreview";
import type { useFileRoutes } from "./composables/useFileRoutes";
import type { useFileSelection } from "./composables/useFileSelection";
import type { useTransferFeedback } from "./transfers/useTransferFeedback";

const props = defineProps<{
  connectionId: string;
  source?: DataSource;
  actions: FileActions;
  routes: ReturnType<typeof useFileRoutes>;
  selection: ReturnType<typeof useFileSelection>;
  preview: ReturnType<typeof useFilePreview>;
  feedback: FileFeedback;
  transferFeedback: ReturnType<typeof useTransferFeedback>;
  siblingNames: string[];
}>();
const previewOpen = defineModel<boolean>("previewOpen", { default: false });
const emit = defineEmits<{
  retryPreview: [];
  download: [];
  operationComplete: [];
}>();

const a = props.actions;
const selected = computed(() => props.preview.selected.value);
const operation = computed(() => props.feedback.operation.value);
const skipWhat = computed(() =>
  props.transferFeedback.conflictNoun.value.count === 1 ? "it" : "them",
);
const count = computed(() => props.selection.count.value);
const detailsUrl = computed(() => {
  const routeId = props.routes.details.value;
  const entry = selected.value;
  if (!routeId || !entry) return undefined;
  return routeURL(
    props.connectionId,
    routeId,
    props.routes.ctx.value,
    props.routes.params(entry.path),
  );
});
const renameTaken = computed(() =>
  props.siblingNames.filter((n) => n !== selected.value?.name),
);
</script>

<template>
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
      <FilePreviewPane
        :preview="props.preview"
        :feedback="props.feedback"
        @retry="emit('retryPreview')"
        @download="emit('download')"
      />
    </div>
  </Dialog>

  <FileNameDialog
    v-model:visible="a.mkdirOpen.value"
    header="New Folder"
    submit-label="Create"
    placeholder="Folder name"
    :taken="props.siblingNames"
    :busy="operation === 'mkdir'"
    @submit="a.createFolder"
  />

  <FileNameDialog
    v-model:visible="a.renameOpen.value"
    header="Rename"
    submit-label="Rename"
    placeholder="Name"
    select-on-focus
    :taken="renameTaken"
    :initial="selected?.name ?? ''"
    :busy="operation === 'rename'"
    @submit="a.renameSelected"
  />

  <FileConfirmDialog
    v-model:visible="a.deleteOpen.value"
    header="Delete"
    :busy="operation === 'delete'"
    @confirm="a.deleteSelected"
  >
    <template v-if="selected?.isDir">
      Delete the folder <strong>{{ selected.name }}</strong> and everything
      inside it? This cannot be undone.
    </template>
    <template v-else>
      Delete <strong>{{ selected?.name }}</strong>? This cannot be undone.
    </template>
  </FileConfirmDialog>

  <FileChmodDialog
    v-model:visible="a.chmodOpen.value"
    :resume="a.resuming.value"
    :count="count"
    :initial-mode="a.chmodInitialMode.value"
    :has-folders="a.selectionFolders.value > 0"
    :busy="operation === 'chmod'"
    @apply="a.bulkChmod"
  />

  <FilePropertiesDialog
    v-if="selected"
    v-model:visible="a.propertiesOpen.value"
    :resume="a.resuming.value"
    :entry="selected"
    :can-chmod="props.routes.canChmod.value"
    :can-chown="props.routes.canChown.value"
    :details-url="detailsUrl"
    :busy="operation === 'chmod' || operation === 'chown'"
    @apply="a.applyProperties"
  />

  <FileConfirmDialog
    v-model:visible="a.accessOpen.value"
    header="Change access"
    confirm-label="Apply"
    :phrase="a.accessPhrase.value"
    :phrase-hint="
      (a.accessChange.value?.names.length ?? 0) > 1
        ? 'Enter the number of selected items.'
        : 'Type the name exactly as shown.'
    "
    :busy="operation === 'chmod' || operation === 'chown'"
    @confirm="a.confirmAccess"
  >
    <template v-if="a.accessChange.value">
      <p>
        Change
        <template v-if="a.accessChange.value.names.length === 1">
          <strong>{{ a.accessChange.value.names[0] }}</strong>
        </template>
        <template v-else>
          {{ a.accessChange.value.names.length }} items
        </template>
        to:
      </p>
      <ul class="mt-1.5 list-disc pl-5">
        <li v-if="a.accessChange.value.mode">
          permissions <code>{{ a.accessChange.value.mode }}</code>
        </li>
        <li v-if="a.accessChange.value.owner">
          owner <code>{{ a.accessChange.value.owner }}</code>
        </li>
        <li v-if="a.accessChange.value.group">
          group <code>{{ a.accessChange.value.group }}</code>
        </li>
      </ul>
      <p class="mt-2">
        A wrong owner or mode can lock users, services or this connection out of
        these files.
      </p>
    </template>
  </FileConfirmDialog>

  <FileConfirmDialog
    v-model:visible="a.bulkDeleteOpen.value"
    header="Delete selection"
    :busy="operation === 'delete'"
    @confirm="a.bulkDelete"
  >
    Delete {{ count }} {{ count === 1 ? "item" : "items" }}?
    <template v-if="a.selectionFolders.value">
      {{
        a.selectionFolders.value === 1
          ? "The selected folder is deleted with everything inside it."
          : `The ${a.selectionFolders.value} selected folders are deleted with everything inside them.`
      }}
    </template>
    This cannot be undone.
  </FileConfirmDialog>

  <FileConfirmDialog
    :visible="props.transferFeedback.conflicts.value.length > 0"
    :header="`Replace existing ${props.transferFeedback.conflictNoun.value.label}?`"
    confirm-label="Replace"
    cancel-label="Skip"
    @update:visible="(open) => !open && props.transferFeedback.skipConflicts()"
    @confirm="props.transferFeedback.replaceConflicts"
  >
    {{ props.transferFeedback.conflictMessage.value }}. Replace the existing
    {{ props.transferFeedback.conflictNoun.value.label
    }}<template v-if="props.transferFeedback.keepBothMode.value"
      >, skip {{ skipWhat }}, or keep both under a numbered name.</template
    ><template v-else> or skip {{ skipWhat }}.</template>
    <span
      v-if="props.transferFeedback.keepBothMode.value === 'checked'"
      class="mt-2 block text-xs text-muted-color"
      data-test="keep-both-best-effort"
    >
      Keep both is best-effort on this protocol: the numbered name is checked
      just before writing, so another write racing for the same name could still
      replace it.
    </span>
    <template #actions>
      <Button
        v-if="props.transferFeedback.keepBothMode.value"
        type="button"
        label="Keep both"
        severity="secondary"
        data-test="conflict-keep-both"
        @click="props.transferFeedback.keepBothConflicts"
      />
    </template>
  </FileConfirmDialog>

  <FileOperationDialog
    v-if="a.operationOpen.value && a.fileOperationRouteId.value"
    v-model:visible="a.operationOpen.value"
    :connection-id="props.connectionId"
    :ctx="props.routes.ctx.value"
    :route-id="a.fileOperationRouteId.value"
    :operation="a.fileOperation.value"
    :paths="a.operationPaths.value"
    :default-destination="a.destPath.value"
    :conflict-reason="a.operationConflict.value"
    :folder-source="props.source"
    :path-param="props.routes.pathParam.value"
    @complete="emit('operationComplete')"
  />
</template>
