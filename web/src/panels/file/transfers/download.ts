import { apiFetch } from "@/api/client";

// A download is read into the tab, with progress and cancel, up to this size;
// a larger one goes straight to the browser's download manager instead of
// filling memory.
export const BUFFERED_DOWNLOAD_LIMIT = 512 * 1024 * 1024;

export async function downloadWithProgress(
  url: string,
  name: string,
  signal: AbortSignal,
  onProgress: (loaded: number, total: number) => void,
): Promise<void> {
  const res = await apiFetch(url, { signal });
  const total = Number(res.headers.get("Content-Length")) || 0;
  const type = res.headers.get("Content-Type") ?? "application/octet-stream";
  const reader = res.body?.getReader();
  if (!reader) {
    saveBlob(await res.blob(), name);
    return;
  }
  const chunks: BlobPart[] = [];
  let loaded = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    chunks.push(value);
    loaded += value.byteLength;
    onProgress(loaded, total);
  }
  saveBlob(new Blob(chunks, { type }), name);
}

function clickLink(href: string, name: string): void {
  const link = document.createElement("a");
  link.href = href;
  link.download = name;
  link.rel = "noopener";
  link.hidden = true;
  document.body.appendChild(link);
  link.click();
  link.remove();
}

export function saveBlob(blob: Blob, name: string): void {
  const href = URL.createObjectURL(blob);
  clickLink(href, name);
  window.setTimeout(() => URL.revokeObjectURL(href), 60_000);
}

export function handOffDownload(url: string, name: string): void {
  clickLink(url, name);
}
