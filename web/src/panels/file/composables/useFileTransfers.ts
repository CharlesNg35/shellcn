import { computed, ref } from "vue";
import { downloadRoute } from "@/api/dataSource";
import type { FileEntry } from "@/types/projection";
import { formatBytes } from "../fileTypes";
import {
  dropEntries,
  fromPicked,
  hasFolder,
  readDropped,
  type PickedFolderTree,
} from "../transfers/folderEntries";
import { useTransferStore } from "../transfers/useTransferStore";
import type { TransferTarget, UploadTarget } from "../transfers/types";
import type { FileFeedback } from "./useFileFeedback";
import type { FileRoutes } from "./useFileRoutes";

export interface FileTransfersOptions {
  connectionId: () => string;
  routes: FileRoutes;
  feedback: FileFeedback;
  cwd: () => string;
}

function sizeWarning(files: File[], maxBytes: number): string {
  if (files.length === 1) {
    const file = files[0]!;
    return `${file.name} is ${formatBytes(file.size)}. Maximum upload size is ${formatBytes(maxBytes)}.`;
  }
  const names = files
    .slice(0, 3)
    .map((file) => file.name)
    .join(", ");
  const more = files.length > 3 ? ` and ${files.length - 3} more` : "";
  return `${files.length} files are over the ${formatBytes(maxBytes)} upload limit: ${names}${more}.`;
}

export function baseName(path: string): string {
  const trimmed = path.replace(/\/+$/, "");
  const idx = trimmed.lastIndexOf("/");
  return idx >= 0 ? trimmed.slice(idx + 1) : trimmed;
}

// Hands uploads and downloads to the shared transfer queue, so they keep
// going when this panel is closed or switched away from.
export function useFileTransfers(options: FileTransfersOptions) {
  const { routes, feedback } = options;
  const store = useTransferStore();
  const uploadConfig = computed(() => routes.config.value?.upload);
  const multipleUpload = computed(() => uploadConfig.value?.multiple ?? true);
  const uploadFieldName = computed(
    () => uploadConfig.value?.fieldName ?? "files",
  );
  const maxUploadBytes = computed(() => uploadConfig.value?.maxBytes);
  const canUploadFolders = computed(
    () => routes.canUpload.value && routes.canMkdir.value,
  );
  const warning = ref("");

  function uploadTarget(): UploadTarget | null {
    const routeId = routes.upload.value;
    if (!routeId || !routes.canUpload.value) return null;
    return {
      connectionId: options.connectionId(),
      routeId,
      ctx: routes.ctx.value,
      baseParams: routes.baseParams(),
      pathParam: routes.pathParam.value,
      fieldName: uploadFieldName.value,
      maxBytes: maxUploadBytes.value,
      keepBoth: uploadConfig.value?.keepBoth,
      mkdirRouteId: routes.canMkdir.value ? routes.mkdir.value : undefined,
    };
  }

  // Files over the size limit are refused up front, named in one warning;
  // the rest still go.
  function upload(files: File[]): void {
    const target = uploadTarget();
    if (!target || files.length === 0) return;
    const max = maxUploadBytes.value ?? 0;
    const tooLarge = max > 0 ? files.filter((f) => f.size > max) : [];
    warning.value = tooLarge.length ? sizeWarning(tooLarge, max) : "";
    const accepted = files.filter((f) => !tooLarge.includes(f));
    if (accepted.length) store.upload(target, options.cwd(), accepted);
  }

  function uploadTree(tree: PickedFolderTree): void {
    const target = uploadTarget();
    if (!target) return;
    if (!canUploadFolders.value) {
      warning.value =
        "This browser cannot create folders, so it cannot upload one.";
      return;
    }
    if (!tree.files.length && !tree.dirs.length) return;
    warning.value = "";
    store.uploadTree(target, options.cwd(), tree);
  }

  function uploadPickedFolder(files: File[]): void {
    try {
      uploadTree(fromPicked(files));
    } catch (e) {
      warning.value = (e as Error).message;
    }
  }

  // A drop that carries a folder is walked for its contents; plain files go
  // up as they are.
  async function uploadDrop(
    event: DragEvent,
    files: File[] | null,
  ): Promise<void> {
    const entries = dropEntries(event);
    if (!hasFolder(entries)) {
      if (files?.length) upload(files);
      return;
    }
    try {
      uploadTree(await readDropped(entries));
    } catch (e) {
      warning.value = (e as Error).message;
    }
  }

  function downloadTarget(): TransferTarget | null {
    const routeId = routes.download.value;
    if (!routeId) return null;
    return {
      connectionId: options.connectionId(),
      routeId,
      ctx: routes.ctx.value,
      baseParams: routes.baseParams(),
      pathParam: routes.pathParam.value,
    };
  }

  function download(entry: FileEntry): void {
    const target = downloadTarget();
    if (!target || entry.isDir) return;
    store.download(target, entry.path, entry.name, entry.size ?? 0);
  }

  async function downloadArchive(paths: string[]): Promise<void> {
    const routeId = routes.archive.value;
    if (!routeId || paths.length === 0) return;
    await feedback.run(
      "archive",
      () =>
        downloadRoute(
          options.connectionId(),
          routeId,
          routes.ctx.value,
          routes.baseParams(),
          { paths },
          { onError: (e) => feedback.notifyError(e) },
        ),
      {
        success:
          "Preparing the archive. It downloads as soon as the server starts sending it.",
      },
    );
  }

  const uploadTitle = computed(() =>
    maxUploadBytes.value
      ? `Upload files (up to ${formatBytes(maxUploadBytes.value)} each)`
      : "Upload files",
  );

  return {
    multipleUpload,
    uploadFieldName,
    maxUploadBytes,
    canUploadFolders,
    uploadTitle,
    warning,
    upload,
    uploadPickedFolder,
    uploadDrop,
    download,
    downloadArchive,
  };
}
