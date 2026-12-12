import { computed, ref } from "vue";
import { routeURL, uploadFiles, type UploadProgress } from "@/api/dataSource";
import { apiFetch } from "@/api/client";
import { formatBytes } from "../fileTypes";
import type { FileFeedback } from "./useFileFeedback";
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

  function validFiles(files: File[]): File[] | null {
    const maxBytes = maxUploadBytes.value ?? 0;
    if (maxBytes <= 0) return files;
    const oversized = files.filter((file) => file.size > maxBytes);
    if (!oversized.length) return files;
    warning.value = uploadSizeWarning(oversized, maxBytes);
    return null;
  }

  async function upload(files: File[]): Promise<void> {
    const routeId = routes.upload.value;
    if (!routeId || files.length === 0) return;
    const accepted = validFiles(files);
    if (!accepted) return;
    warning.value = "";
    const total = files.reduce((sum, file) => sum + file.size, 0);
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
    try {
      await feedback.run(
        "upload",
        () =>
          uploadFiles(
            options.connectionId(),
            routeId,
            routes.ctx.value,
            accepted,
            routes.params(options.cwd()),
            uploadFieldName.value,
            {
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
        },
      );
    } finally {
      progress.value = null;
      label.value = "";
    }
  }

  async function downloadArchive(paths: string[]): Promise<void> {
    const routeId = routes.archive.value;
    if (!routeId || paths.length === 0) return;
    await feedback.run(
      "archive",
      async () => {
        const url = routeURL(
          options.connectionId(),
          routeId,
          routes.ctx.value,
          routes.baseParams(),
        );
        const res = await apiFetch(url, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ paths }),
        });
        const blob = await res.blob();
        const href = URL.createObjectURL(blob);
        const a = document.createElement("a");
        a.href = href;
        a.download =
          paths.length === 1 ? `${baseName(paths[0]!)}.zip` : "archive.zip";
        document.body.appendChild(a);
        a.click();
        a.remove();
        URL.revokeObjectURL(href);
      },
      { success: "Archive ready." },
    );
  }

  return {
    multipleUpload,
    uploadFieldName,
    maxUploadBytes,
    progress,
    label,
    warning,
    upload,
    downloadArchive,
  };
}
