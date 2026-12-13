import { computed, watch, type Ref } from "vue";
import { useDebounceFn, useDropZone, useFileDialog } from "@vueuse/core";
import type { FileUploadUploaderEvent } from "primevue/fileupload";
import { useTransferFeedback } from "../transfers/useTransferFeedback";
import { useTransferStore } from "../transfers/useTransferStore";
import type { FileFeedback } from "./useFileFeedback";
import type { FileRoutes } from "./useFileRoutes";
import { useFileTransfers } from "./useFileTransfers";

export interface FileUploadsOptions {
  connectionId: () => string;
  routes: FileRoutes;
  feedback: FileFeedback;
  cwd: Ref<string>;
  dropZone: Ref<HTMLElement | null>;
  refresh: () => Promise<void>;
}

// Everything that brings files in: the upload button, a picked folder, files
// dropped from the desktop, and the refresh once they land.
export function useFileUploads(options: FileUploadsOptions) {
  const { routes, cwd } = options;
  const transfers = useFileTransfers({
    connectionId: options.connectionId,
    routes,
    feedback: options.feedback,
    cwd: () => cwd.value,
  });
  const store = useTransferStore();
  const conflicts = useTransferFeedback(options.connectionId, options.feedback);

  // Uploads finish after the user may have moved on, so a folder refreshes
  // only when it is the one on screen.
  const refreshAfterUpload = useDebounceFn(() => options.refresh(), 300);
  watch(
    () => store.lastChange,
    (change) => {
      if (
        change?.connectionId === options.connectionId() &&
        change.dir === cwd.value
      )
        void refreshAfterUpload();
    },
    // One finished transfer can announce several folders in a row (a move
    // changes both sides); a deferred watcher would see only the last.
    { flush: "sync" },
  );

  const folderDialog = useFileDialog({
    directory: true,
    multiple: true,
    reset: true,
  });
  folderDialog.onChange((files) => {
    if (files?.length) transfers.uploadPickedFolder([...files]);
  });

  const { isOverDropZone } = useDropZone(options.dropZone, {
    onDrop: (files, event) => {
      if (routes.canUpload.value) void transfers.uploadDrop(event, files);
    },
    multiple: transfers.multipleUpload.value,
    // Rows dragged inside the app are moves, not uploads.
    checkValidity: (items) => {
      const list = Array.from(items);
      return (
        list.some((i) => i.kind === "file") &&
        (transfers.multipleUpload.value || list.length <= 1)
      );
    },
  });
  const dropActive = computed(
    () => isOverDropZone.value && routes.canUpload.value,
  );

  function upload(event: FileUploadUploaderEvent): void {
    const files = Array.isArray(event.files) ? event.files : [event.files];
    transfers.upload(files);
  }

  return {
    transfers,
    conflicts,
    dropActive,
    upload,
    pickFolder: () => folderDialog.open(),
  };
}
