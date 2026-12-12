import { computed, onScopeDispose, ref } from "vue";
import {
  downloadRoute,
  UploadCancelledError,
  uploadFiles,
  type UploadProgress,
} from "@/api/dataSource";
import { ApiError } from "@/api/client";
import { formatBytes } from "../fileTypes";
import { describeFileError, type FileFeedback } from "./useFileFeedback";
import type { FileRoutes } from "./useFileRoutes";

export interface FileTransfersOptions {
  connectionId: () => string;
  routes: FileRoutes;
  feedback: FileFeedback;
  cwd: () => string;
  afterUpload: () => Promise<void>;
}

function uploadSizeWarning(files: File[], maxBytes: number): string {
  const names = files
    .slice(0, 3)
    .map((file) => file.name)
    .join(", ");
  const suffix = files.length > 3 ? ` and ${files.length - 3} more` : "";
  if (files.length === 1) {
    const file = files[0]!;
    return `${file.name} is ${formatBytes(file.size)}. Maximum upload size is ${formatBytes(maxBytes)}.`;
  }
  return `${files.length} files exceed the ${formatBytes(maxBytes)} upload limit: ${names}${suffix}.`;
}

export function baseName(path: string): string {
  const trimmed = path.replace(/\/+$/, "");
  const idx = trimmed.lastIndexOf("/");
  return idx >= 0 ? trimmed.slice(idx + 1) : trimmed;
}

export function useFileTransfers(options: FileTransfersOptions) {
  const { routes, feedback } = options;
  const uploadConfig = computed(() => routes.config.value?.upload);
  const multipleUpload = computed(() => uploadConfig.value?.multiple ?? true);
  const uploadFieldName = computed(
    () => uploadConfig.value?.fieldName ?? "files",
  );
  const maxUploadBytes = computed(() => uploadConfig.value?.maxBytes);
  const progress = ref<UploadProgress | null>(null);
  const label = ref("");
  const warning = ref("");
  // A refused upload that would replace existing files, waiting for consent.
  const conflict = ref<{ files: File[]; message: string } | null>(null);

  let controller: AbortController | null = null;
  onScopeDispose(() => controller?.abort());

  function validFiles(files: File[]): File[] | null {
    const maxBytes = maxUploadBytes.value ?? 0;
    if (maxBytes <= 0) return files;
    const oversized = files.filter((file) => file.size > maxBytes);
    if (oversized.length) {
      warning.value = uploadSizeWarning(oversized, maxBytes);
      return null;
    }
    const total = files.reduce((sum, file) => sum + file.size, 0);
    if (total > maxBytes) {
      warning.value = `These ${files.length} files add up to ${formatBytes(total)}; one upload can carry at most ${formatBytes(maxBytes)}. Upload them in smaller batches.`;
      return null;
    }
    return files;
  }

  async function upload(files: File[], overwrite = false): Promise<void> {
    const routeId = routes.upload.value;
    if (!routeId || files.length === 0) return;
    if (controller) {
      warning.value =
        "An upload is already running. Wait for it to finish or cancel it first.";
      return;
    }
    const accepted = validFiles(files);
    if (!accepted) return;
    warning.value = "";
    const total = accepted.reduce((sum, file) => sum + file.size, 0);
    label.value =
      accepted.length === 1
        ? (accepted[0]?.name ?? "file")
        : `${accepted.length} files (${formatBytes(total)})`;
    progress.value = {
      loaded: 0,
      total,
      percent: 0,
      indeterminate: total <= 0,
    };
    const current = new AbortController();
    controller = current;
    try {
      await feedback.run(
        "upload",
        () =>
          uploadFiles(
            options.connectionId(),
            routeId,
            routes.ctx.value,
            accepted,
            overwrite
              ? { ...routes.params(options.cwd()), overwrite: "1" }
              : routes.params(options.cwd()),
            uploadFieldName.value,
            {
              signal: current.signal,
              onProgress: (next) => {
                progress.value = next;
              },
            },
          ),
        {
          success:
            accepted.length === 1
              ? "Uploaded 1 file."
              : `Uploaded ${accepted.length} files.`,
          after: options.afterUpload,
          quiet: (e) => {
            if (e instanceof ApiError && e.status === 409 && !overwrite) {
              conflict.value = {
                files: accepted,
                message: describeFileError(e),
              };
              return true;
            }
            return e instanceof UploadCancelledError;
          },
        },
      );
    } finally {
      if (controller === current) controller = null;
      progress.value = null;
      label.value = "";
    }
  }

  function replaceExisting(): Promise<void> {
    const pending = conflict.value;
    conflict.value = null;
    return pending ? upload(pending.files, true) : Promise.resolve();
  }

  function cancelUpload(): void {
    if (!controller) return;
    controller.abort();
    feedback.notifyInfo("Upload cancelled. Nothing was written.");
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

  return {
    multipleUpload,
    uploadFieldName,
    maxUploadBytes,
    progress,
    label,
    warning,
    conflict,
    upload,
    replaceExisting,
    cancelUpload,
    downloadArchive,
  };
}
