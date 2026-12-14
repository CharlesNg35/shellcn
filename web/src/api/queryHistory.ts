import { api, type RequestOptions } from "./client";

export type QueryRunStatus = "ok" | "error" | "cancelled";

export interface QueryHistoryItem {
  id: string;
  scope: string;
  query: string;
  status: QueryRunStatus;
  elapsedMs: number;
  rowCount: number;
  statements: number;
  createdAt: string;
}

export interface QueryHistoryPage {
  items: QueryHistoryItem[];
  hasMore: boolean;
}

export interface QueryHistoryFilter {
  // An empty scope lists every scope of the connection.
  scope?: string;
  q?: string;
  limit?: number;
  // Id of the last item of the previous page.
  before?: string;
}

export interface RecordQueryRun {
  scope: string;
  query: string;
  status: QueryRunStatus;
  elapsedMs?: number;
  rowCount?: number;
  statements?: number;
}

export interface SavedQuery {
  id: string;
  name: string;
  scope: string;
  query: string;
  createdAt: string;
  updatedAt: string;
}

export interface SavedQueryInput {
  name: string;
  scope: string;
  query: string;
}

function historyPath(connectionId: string): string {
  return `/connections/${encodeURIComponent(connectionId)}/query-history`;
}

function savedPath(connectionId: string): string {
  return `/connections/${encodeURIComponent(connectionId)}/saved-queries`;
}

function queryString(params: Record<string, string | number | undefined>) {
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== "") search.set(key, String(value));
  }
  const text = search.toString();
  return text ? `?${text}` : "";
}

export function listHistory(
  connectionId: string,
  filter: QueryHistoryFilter = {},
  options?: RequestOptions,
): Promise<QueryHistoryPage> {
  return api.get<QueryHistoryPage>(
    historyPath(connectionId) +
      queryString({
        scope: filter.scope,
        q: filter.q?.trim(),
        limit: filter.limit,
        before: filter.before,
      }),
    options,
  );
}

export function recordHistory(
  connectionId: string,
  run: RecordQueryRun,
): Promise<QueryHistoryItem> {
  return api.post<QueryHistoryItem>(historyPath(connectionId), run);
}

export function deleteHistory(
  connectionId: string,
  entryId: string,
): Promise<void> {
  return api.del<void>(
    `${historyPath(connectionId)}/${encodeURIComponent(entryId)}`,
  );
}

export function clearHistory(connectionId: string): Promise<void> {
  return api.del<void>(historyPath(connectionId));
}

export function listSaved(
  connectionId: string,
  q?: string,
  options?: RequestOptions,
): Promise<SavedQuery[]> {
  return api.get<SavedQuery[]>(
    savedPath(connectionId) + queryString({ q: q?.trim() }),
    options,
  );
}

export function createSaved(
  connectionId: string,
  input: SavedQueryInput,
): Promise<SavedQuery> {
  return api.post<SavedQuery>(savedPath(connectionId), input);
}

export function updateSaved(
  connectionId: string,
  id: string,
  input: SavedQueryInput,
): Promise<SavedQuery> {
  return api.put<SavedQuery>(
    `${savedPath(connectionId)}/${encodeURIComponent(id)}`,
    input,
  );
}

export function deleteSaved(connectionId: string, id: string): Promise<void> {
  return api.del<void>(`${savedPath(connectionId)}/${encodeURIComponent(id)}`);
}
