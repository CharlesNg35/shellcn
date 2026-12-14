export const API_BASE = "/api";

// ApiFieldError locates one invalid input value reported by the server.
export interface ApiFieldError {
  field: string;
  path: string;
  message: string;
}

// ConfirmPrompt is what a held critical request needs: the phrase the gateway
// derived from the request, and what will run.
export interface ConfirmPrompt {
  expected: string;
  action: string;
  targets?: string[];
  count?: number;
  // context is every route parameter of the held request, so the dialog can
  // show the whole target (schema and table, namespace and name).
  context?: { name: string; value: string }[];
}

export class ApiError extends Error {
  readonly status: number;
  readonly authRequired: boolean;
  readonly fields: ApiFieldError[];
  // Set when the server says the connection itself is gone for this user
  // (deleted, or their access revoked), not just a resource inside it.
  goneConnectionId?: string;
  // On a 428, the gateway's description of the held critical request.
  confirmation?: ConfirmPrompt;

  constructor(
    status: number,
    message: string,
    authRequired = false,
    fields: ApiFieldError[] = [],
  ) {
    super(message);
    this.status = status;
    this.authRequired = authRequired;
    this.fields = fields;
    this.name = "ApiError";
  }
}

type ConnectionGoneListener = (connectionId: string) => void;
const goneListeners = new Set<ConnectionGoneListener>();

export function onConnectionGone(fn: ConnectionGoneListener): () => void {
  goneListeners.add(fn);
  return () => goneListeners.delete(fn);
}

const CONNECTION_PATH = /\/api\/connections\/([^/?#]+)/;

function goneConnectionId(res: Response, url: string): string | undefined {
  if (res.headers.get("X-ShellCN-Connection") !== "gone") return undefined;
  const id = CONNECTION_PATH.exec(url)?.[1];
  return id ? decodeURIComponent(id) : undefined;
}

let csrfToken = "";
export function setCsrfToken(token: string): void {
  csrfToken = token;
}
export function getCsrfToken(): string {
  return csrfToken;
}

export type ApiErrorHandler = (err: ApiError) => void;
let errorHandler: ApiErrorHandler | null = null;
export function setApiErrorHandler(fn: ApiErrorHandler | null): void {
  errorHandler = fn;
}

const MUTATING = new Set(["POST", "PUT", "PATCH", "DELETE"]);

export function reportApiError(err: ApiError): void {
  errorHandler?.(err);
}

export interface RequestOptions {
  // Lets the request finish while the page unloads.
  keepalive?: boolean;
  // The caller shows the failure in place (an inline error with Retry), so the
  // app-wide error toast would report it twice. A 401 still reaches the
  // handler, which signs the user in again.
  inlineErrors?: boolean;
}

function report(err: ApiError, opts: RequestOptions): void {
  if (!opts.inlineErrors || err.status === 401) reportApiError(err);
}

export function apiErrorFromResponse(
  status: number,
  statusText: string,
  body: string,
  authRequired = false,
): ApiError {
  let message = statusText;
  let fields: ApiFieldError[] = [];
  let confirmation: ConfirmPrompt | undefined;
  try {
    const parsed = JSON.parse(body) as {
      error?: string;
      fields?: ApiFieldError[];
      confirmation?: ConfirmPrompt;
    };
    if (parsed.error) message = parsed.error;
    if (Array.isArray(parsed.fields)) fields = parsed.fields;
    confirmation = parsed.confirmation;
  } catch {
    if (body) message = body;
  }
  const err = new ApiError(status, message, authRequired, fields);
  if (confirmation?.expected) err.confirmation = confirmation;
  return err;
}

async function responseError(res: Response): Promise<ApiError> {
  return apiErrorFromResponse(
    res.status,
    res.statusText,
    await res.text(),
    res.headers.get("X-ShellCN-Auth") === "required",
  );
}

export async function apiFetch(
  input: RequestInfo | URL,
  init: RequestInit = {},
  opts: RequestOptions = {},
): Promise<Response> {
  const method = (init.method ?? "GET").toUpperCase();
  const headers = new Headers(init.headers);
  if (MUTATING.has(method) && csrfToken && !headers.has("X-CSRF-Token")) {
    headers.set("X-CSRF-Token", csrfToken);
  }

  // fetch rejects a GET/HEAD request that carries a body; strip it so callers
  // that pass one (e.g. an action invoked over GET) don't fail as a network error.
  const body = method === "GET" || method === "HEAD" ? undefined : init.body;

  let res: Response;
  try {
    res = await fetch(input, {
      ...init,
      method,
      headers,
      body,
      keepalive: init.keepalive ?? opts.keepalive,
    });
  } catch (e) {
    if (init.signal?.aborted) throw init.signal.reason ?? e;
    const err = new ApiError(0, "Network error. Is the gateway reachable?");
    report(err, opts);
    throw err;
  }

  if (res.status === 304 && headers.has("If-None-Match")) return res;
  if (!res.ok) {
    const err = await responseError(res);
    const url = input instanceof Request ? input.url : String(input);
    err.goneConnectionId = goneConnectionId(res, url);
    report(err, opts);
    if (err.goneConnectionId) {
      for (const fn of goneListeners) fn(err.goneConnectionId);
    }
    throw err;
  }
  return res;
}

export type Revalidated<T> =
  { changed: false } | { changed: true; body: T; etag: string };

// Re-reads path only if it changed since etag: an unchanged resource costs the
// server a version check and answers 304 with no body.
async function getIfChanged<T>(
  path: string,
  etag: string,
  options: RequestOptions = {},
): Promise<Revalidated<T>> {
  const res = await apiFetch(
    API_BASE + path,
    {
      headers: etag ? { "If-None-Match": etag } : undefined,
      cache: "no-store",
    },
    options,
  );
  if (res.status === 304) return { changed: false };
  return {
    changed: true,
    body: (await res.json()) as T,
    etag: res.headers.get("ETag") ?? "",
  };
}

async function request<T>(
  method: string,
  path: string,
  body?: unknown,
  options: RequestOptions = {},
): Promise<T> {
  const headers: Record<string, string> = {};
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (MUTATING.has(method) && csrfToken) headers["X-CSRF-Token"] = csrfToken;

  const res = await apiFetch(
    API_BASE + path,
    {
      method,
      headers: Object.keys(headers).length ? headers : undefined,
      body: body !== undefined ? JSON.stringify(body) : undefined,
    },
    options,
  );
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}

export const api = {
  get: <T>(path: string, options?: RequestOptions) =>
    request<T>("GET", path, undefined, options),
  getIfChanged,
  post: <T>(path: string, body?: unknown, options?: RequestOptions) =>
    request<T>("POST", path, body, options),
  put: <T>(path: string, body?: unknown, options?: RequestOptions) =>
    request<T>("PUT", path, body, options),
  patch: <T>(path: string, body?: unknown, options?: RequestOptions) =>
    request<T>("PATCH", path, body, options),
  del: <T>(path: string, body?: unknown, options?: RequestOptions) =>
    request<T>("DELETE", path, body, options),
};
