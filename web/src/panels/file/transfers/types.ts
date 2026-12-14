import type { KeepBothMode } from "@/types/projection";
import type { ResolveContext } from "@/api/dataSource";

export const TransferState = {
  Queued: "queued",
  Running: "running",
  Processing: "processing",
  Conflict: "conflict",
  Done: "done",
  Failed: "failed",
  Cancelled: "cancelled",
} as const;
export type TransferState = (typeof TransferState)[keyof typeof TransferState];

// copy and move run on the server between two connections.
export type TransferKind = "upload" | "download" | "copy" | "move";

// Where a transfer goes: the route, its resolve context and the params every
// file operation of that browser shares (controls, source params).
export interface TransferTarget {
  connectionId: string;
  routeId: string;
  ctx: ResolveContext;
  baseParams: Record<string, string>;
  pathParam: string;
}

export interface UploadTarget extends TransferTarget {
  fieldName: string;
  maxBytes?: number;
  keepBoth?: KeepBothMode;
  mkdirRouteId?: string;
}

export interface Transfer {
  id: string;
  kind: TransferKind;
  connectionId: string;
  // Transfers started together (one pick or drop) report back together.
  batch: number;
  // name is what the user recognises: the file name, or its path inside an
  // uploaded folder.
  name: string;
  // dir is the folder an upload lands in, or the folder a download came from.
  dir: string;
  size: number;
  loaded: number;
  state: TransferState;
  error?: string;
  // The browser's download manager took over a download too large to buffer.
  handedOff?: boolean;
  // Retrying cannot help (the file is over the upload limit).
  fatal?: boolean;
  // An upload whose route can keep the existing file and land as a copy.
  keepBoth?: KeepBothMode;
  // A copy or move to another connection lands there; files and current
  // follow its progress, since its total size is not known up front.
  targetConnectionId?: string;
  // Every entry it carries is a folder.
  isDir?: boolean;
  files?: number;
  current?: string;
  startedAt?: number;
  finishedAt?: number;
}

export const ACTIVE_STATES: ReadonlySet<TransferState> = new Set([
  TransferState.Queued,
  TransferState.Running,
  TransferState.Processing,
]);

export function isActive(t: Transfer): boolean {
  return ACTIVE_STATES.has(t.state);
}
