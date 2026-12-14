import { API_BASE, apiFetch } from "./client";

// One side of a cross-connection transfer: a connection's file browser, named
// by its listing route, with the params its operations share.
export interface FileBrowserEnd {
  connectionId: string;
  listing: string;
  params: Record<string, string>;
}

export interface TransferItem {
  path: string;
  isDir: boolean;
  size?: number;
}

export type TransferConflict = "fail" | "overwrite" | "keep_both";

export interface CrossTransferRequest {
  mode: "copy" | "move";
  source: FileBrowserEnd;
  items: TransferItem[];
  target: FileBrowserEnd;
  folder: string;
  conflict: TransferConflict;
  // A retry: continue into what the earlier attempt left instead of asking
  // about it.
  resume?: boolean;
}

export interface CrossTransferStatus {
  id: string;
  done: boolean;
  outcome?: "complete" | "failed" | "cancelled";
  error?: string;
  files: number;
  folders: number;
  bytes: number;
  current?: string;
  // The failure would happen again on a retry.
  final?: boolean;
}

const base = `${API_BASE}/transfers`;

export async function startCrossTransfer(
  req: CrossTransferRequest,
): Promise<string> {
  const res = await apiFetch(base, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(req),
  });
  return ((await res.json()) as { id: string }).id;
}

export async function crossTransferStatus(
  id: string,
  signal?: AbortSignal,
): Promise<CrossTransferStatus> {
  const res = await apiFetch(`${base}/${encodeURIComponent(id)}`, { signal });
  return (await res.json()) as CrossTransferStatus;
}

export async function cancelCrossTransfer(id: string): Promise<void> {
  await apiFetch(`${base}/${encodeURIComponent(id)}`, { method: "DELETE" });
}
