import type { TrustChallenge } from "./connectionSession";
import { api } from "./client";
import type {
  ConnectionDetail,
  ConnectionFolder,
  ConnectionSummary,
} from "../types/projection";

export interface ConnectionCreate {
  name: string;
  protocol: string;
  transport: string;
  config: Record<string, unknown>;
  preserveCredentials: string[];
  recording: Record<string, unknown>;
  aiMode?: string;
  aiAllowDestructive?: boolean;
  aiAutoApprove?: boolean;
  environment?: string;
}

export interface ConnectionUpdate {
  name: string;
  transport: string;
  config: Record<string, unknown>;
  preserveCredentials: string[];
  recording: Record<string, unknown>;
  aiMode?: string;
  aiAllowDestructive?: boolean;
  aiAutoApprove?: boolean;
  environment?: string;
  // version is the one the form loaded; a save is refused (409) when the
  // connection has changed since, and (400) without one.
  version: number;
}

export interface ConnectionTestInput {
  protocol: string;
  transport: string;
  connectionId?: string;
  config: Record<string, unknown>;
  preserveCredentials?: string[];
}

export interface ConnectionTestResult {
  ok: boolean;
  latencyMs?: number;
  cause?: string;
  message?: string;
  trust?: TrustChallenge;
}

export interface LayoutItem {
  connectionId: string;
  folderId?: string;
  sortOrder: number;
}

export interface LayoutFolderItem {
  folderId: string;
  parentId?: string;
  sortOrder: number;
}

export const connectionsApi = {
  list: () => api.get<ConnectionSummary[]>("/connections"),
  listIfChanged: (etag: string) =>
    api.getIfChanged<ConnectionSummary[]>("/connections", etag),
  get: (id: string) => api.get<ConnectionDetail>(`/connections/${id}`),
  create: (body: ConnectionCreate) =>
    api.post<ConnectionSummary>("/connections", body),
  update: (id: string, body: ConnectionUpdate) =>
    api.put<ConnectionDetail>(`/connections/${id}`, body),
  // updateAdminSettings changes only the admin-only settings of a connection
  // an administrator does not own.
  updateAdminSettings: (
    id: string,
    body: { name: string; config: Record<string, unknown>; version: number },
  ) => api.put<ConnectionDetail>(`/connections/${id}`, body),
  remove: (id: string) => api.del(`/connections/${id}`),
  saveLayout: (items: LayoutItem[], folders: LayoutFolderItem[]) =>
    api.put("/connections/layout", { items, folders }),
  setFavorite: (id: string, favorite: boolean) =>
    api.put<{ favorite: boolean }>(`/connections/${id}/favorite`, {
      favorite,
    }),
  duplicate: (id: string) =>
    api.post<ConnectionSummary>(`/connections/${id}/duplicate`, {}),
  test: (body: ConnectionTestInput) =>
    api.post<ConnectionTestResult>("/connections/test", body),
};

export interface FolderCreate {
  name: string;
  color: ConnectionFolder["color"];
  parentId?: string;
}

export interface FolderUpdate {
  name: string;
  color: ConnectionFolder["color"];
}

export const connectionFoldersApi = {
  list: () => api.get<ConnectionFolder[]>("/connection-folders"),
  listIfChanged: (etag: string) =>
    api.getIfChanged<ConnectionFolder[]>("/connection-folders", etag),
  create: (body: FolderCreate) =>
    api.post<ConnectionFolder>("/connection-folders", body),
  update: (id: string, body: FolderUpdate) =>
    api.put<ConnectionFolder>(`/connection-folders/${id}`, body),
  remove: (id: string) => api.del(`/connection-folders/${id}`),
};
