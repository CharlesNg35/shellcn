import {
  api,
  API_BASE,
  ApiError,
  getCsrfToken,
  type RequestOptions,
} from "./client";
import type {
  RecordingFilters,
  RecordingFormat,
  RecordingSummary,
} from "../types/projection";

// Recordings only ever accumulate, so every listing carries a bounded window
// that callers widen one page at a time.
export const RECORDINGS_PAGE_SIZE = 200;

function query(f: RecordingFilters, limit: number): string {
  const sp = new URLSearchParams();
  for (const [k, v] of Object.entries(f)) if (v) sp.set(k, String(v));
  sp.set("limit", String(limit));
  return `?${sp.toString()}`;
}

export interface StreamRef {
  routeId: string;
  params?: Record<string, string>;
}

interface RecordingRequestOptions {
  keepalive?: boolean;
}

export interface ChunkResult {
  // The server refused the chunk because the recording reached its size cap.
  capped?: boolean;
}

async function postBinary(
  path: string,
  body: BodyInit,
  options: RecordingRequestOptions = {},
): Promise<ChunkResult> {
  const res = await fetch(API_BASE + path, {
    method: "POST",
    headers: { "X-CSRF-Token": getCsrfToken() },
    body,
    keepalive: options.keepalive,
  });
  if (!res.ok) throw new ApiError(res.status, res.statusText);
  return (await res.json().catch(() => ({}))) as ChunkResult;
}

async function postJSON<T>(
  path: string,
  body: unknown,
  options: RecordingRequestOptions = {},
): Promise<T> {
  const res = await fetch(API_BASE + path, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      "X-CSRF-Token": getCsrfToken(),
    },
    body: JSON.stringify(body ?? {}),
    keepalive: options.keepalive,
  });
  if (!res.ok) throw new ApiError(res.status, res.statusText);
  return (await res.json()) as T;
}

export const recordingsApi = {
  list: (
    f: RecordingFilters = {},
    limit = RECORDINGS_PAGE_SIZE,
    opts?: RequestOptions,
  ) => api.get<RecordingSummary[]>(`/recordings${query(f, limit)}`, opts),
  forConnection: (
    id: string,
    f: RecordingFilters = {},
    limit = RECORDINGS_PAGE_SIZE,
  ) =>
    api.get<RecordingSummary[]>(
      `/connections/${id}/recordings${query(f, limit)}`,
    ),
  get: (id: string) => api.get<RecordingSummary>(`/recordings/${id}`),
  remove: (id: string) => api.del(`/recordings/${id}`),
  contentUrl: (id: string, options: { download?: boolean } = {}) => {
    const sp = new URLSearchParams();
    if (options.download) sp.set("download", "1");
    const suffix = sp.toString();
    return `${API_BASE}/recordings/${id}/content${suffix ? `?${suffix}` : ""}`;
  },

  // Manual terminal recording control on a live stream.
  control: (connectionId: string, ref: StreamRef, action: "start" | "stop") =>
    api.post<RecordingSummary | { ok: true }>(
      `/connections/${connectionId}/recordings/control`,
      { ...ref, action },
    ),

  // Desktop browser-capture chunk lifecycle.
  startDesktop: (
    connectionId: string,
    ref: StreamRef,
    format: RecordingFormat,
  ) =>
    api.post<RecordingSummary>(
      `/connections/${connectionId}/recordings/desktop`,
      { ...ref, format },
    ),
  uploadChunk: (
    recordingId: string,
    index: number,
    chunk: Blob,
    options: RecordingRequestOptions = {},
  ) => {
    const sp = new URLSearchParams({ index: String(index) });
    return postBinary(
      `/recordings/${recordingId}/chunks?${sp.toString()}`,
      chunk,
      options,
    );
  },
  finalize: (recordingId: string, options: RecordingRequestOptions = {}) =>
    options.keepalive
      ? postJSON<RecordingSummary>(
          `/recordings/${recordingId}/finalize`,
          {},
          options,
        )
      : api.post<RecordingSummary>(`/recordings/${recordingId}/finalize`),
  abort: (recordingId: string, options: RecordingRequestOptions = {}) =>
    options.keepalive
      ? postJSON<{ ok: true }>(`/recordings/${recordingId}/abort`, {}, options)
      : api.post<{ ok: true }>(`/recordings/${recordingId}/abort`),
};
