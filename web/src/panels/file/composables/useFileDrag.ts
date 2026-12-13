import { ref } from "vue";
import type { FileEntry } from "@/types/projection";

export const FILE_DRAG_TYPE = "application/x-shellcn-files";

export interface FileDragPayload {
  scope: string;
  paths: string[];
}

export interface FileDragOptions {
  // Drags only move entries within the same scope (connection and root).
  scope: () => string;
  selectedPaths: () => Set<string>;
  downloadUrl: (entry: FileEntry) => string | undefined;
  canMove: () => boolean;
  moveInto: (paths: string[], folder: FileEntry) => void;
}

export function readFileDrag(event: DragEvent): FileDragPayload | null {
  const raw = event.dataTransfer?.getData(FILE_DRAG_TYPE);
  if (!raw) return null;
  try {
    const data = JSON.parse(raw) as FileDragPayload;
    return Array.isArray(data.paths) ? data : null;
  } catch {
    return null;
  }
}

// Rows drag out to the desktop as a download (Chromium's DownloadURL) and onto
// a folder row to move there. A dragged row that is part of the checked
// selection carries the whole selection.
export function useFileDrag(options: FileDragOptions) {
  const over = ref<string | null>(null);

  function draggable(entry: FileEntry): boolean {
    return (
      options.canMove() || (!entry.isDir && Boolean(options.downloadUrl(entry)))
    );
  }

  function start(event: DragEvent, entry: FileEntry): void {
    const dt = event.dataTransfer;
    if (!dt) return;
    const selected = options.selectedPaths();
    const paths = selected.has(entry.path) ? [...selected] : [entry.path];
    const payload: FileDragPayload = { scope: options.scope(), paths };
    dt.setData(FILE_DRAG_TYPE, JSON.stringify(payload));
    dt.setData("text/plain", paths.join("\n"));
    const url = entry.isDir ? undefined : options.downloadUrl(entry);
    if (url) {
      const absolute = new URL(url, window.location.href).href;
      const mime = entry.mime || "application/octet-stream";
      dt.setData("DownloadURL", `${mime}:${entry.name}:${absolute}`);
    }
    dt.effectAllowed = options.canMove() ? "copyMove" : "copy";
  }

  function accepts(event: DragEvent, folder: FileEntry): boolean {
    return (
      folder.isDir &&
      options.canMove() &&
      Boolean(event.dataTransfer?.types.includes(FILE_DRAG_TYPE))
    );
  }

  function enter(event: DragEvent, folder: FileEntry): void {
    if (!accepts(event, folder)) return;
    event.preventDefault();
    if (event.dataTransfer) event.dataTransfer.dropEffect = "move";
    over.value = folder.path;
  }

  function leave(folder: FileEntry): void {
    if (over.value === folder.path) over.value = null;
  }

  function drop(event: DragEvent, folder: FileEntry): void {
    over.value = null;
    if (!accepts(event, folder)) return;
    const data = readFileDrag(event);
    if (!data || data.scope !== options.scope()) return;
    event.preventDefault();
    // useDropZone on the panel must not treat this as an upload.
    event.stopPropagation();
    const paths = data.paths.filter(
      (p) => p !== folder.path && !folder.path.startsWith(`${p}/`),
    );
    if (paths.length) options.moveInto(paths, folder);
  }

  return { over, draggable, start, enter, leave, drop };
}
