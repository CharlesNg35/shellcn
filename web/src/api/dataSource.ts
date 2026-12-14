import { getActivePinia } from "pinia";
import {
  API_BASE,
  apiErrorFromResponse,
  apiFetch,
  ApiError,
  type ConfirmPrompt,
  getCsrfToken,
  reportApiError,
  type RequestOptions,
} from "./client";
import {
  isFinalCloseCode,
  isFinalHttpFailure,
} from "../composables/streamFailure";
import { useConnectionStatusStore } from "../stores/connectionStatus";
import { useScopeStore } from "../stores/scope";
import type { SocketLike } from "../stores/streamChannels";
import type {
  DataSource,
  Page,
  PageRequest,
  Row,
  ResourceEvent,
  ResourceIdentity,
} from "../types/projection";

// Reflect request outcomes in connection health. 4xx errors are operation-level
// and must not mark the connection failed.
async function track<T>(connectionId: string, run: Promise<T>): Promise<T> {
  if (!getActivePinia()) return run;
  const live = useConnectionStatusStore();
  try {
    const result = await run;
    live.connected(connectionId);
    return result;
  } catch (e) {
    if (e instanceof ApiError && (e.status === 0 || e.status >= 500)) {
      live.failed(connectionId, e.message);
    }
    throw e;
  }
}

export interface ResolveContext {
  resource?: ResourceIdentity | null;
  record?: Row | null;
  // response carries an action's JSON result so a follow-up panel's params can
  // reference ${response.x} (see the open_panel action effect).
  response?: Record<string, unknown> | null;
  // controls carries a panel's picker values, so one picker's option source
  // can follow another (${control.database}).
  controls?: Record<string, string> | null;
  // panel is the resource the hosting panel shows, the same on its toolbar,
  // its rows and its detail (${panel.name}); resource is the action's target.
  panel?: ResourceIdentity | null;
  // input carries an action's form values (${input.selector}).
  input?: Record<string, unknown> | null;
  // option holds the label of the option each input value matches; an input
  // with no matching option names its own value (${option.vmid}).
  option?: Record<string, string> | null;
  // connection names the connection (${connection.name}).
  connection?: ConnectionFacts | null;
}

export interface ConnectionFacts {
  id: string;
  name: string;
  protocol: string;
}

function withScope(
  connectionId: string,
  params: Record<string, string>,
): Record<string, string> {
  if (!getActivePinia()) return params;
  return { ...useScopeStore().params(connectionId), ...params };
}

const TOKEN = /\$\{([^}]+)\}/g;

export function interpolate(template: string, ctx: ResolveContext): string {
  return template.replace(TOKEN, (_, raw: string) => {
    const expr = raw.trim();
    const value = lookup(expr, ctx);
    if (value === undefined || value === "") {
      throw new Error(`Cannot resolve "\${${expr}}": no value in context`);
    }
    return value;
  });
}

function lookup(expr: string, ctx: ResolveContext): string | undefined {
  const value = lookupRaw(expr, ctx);
  if (typeof value === "string") return value;
  if (typeof value === "number" || typeof value === "boolean") {
    return String(value);
  }
  return undefined;
}

export function lookupRaw(expr: string, ctx: ResolveContext): unknown {
  if (expr.startsWith("resource.")) {
    const key = expr.slice("resource.".length) as keyof ResourceIdentity;
    return ctx.resource?.[key];
  }
  if (expr.startsWith("record.")) {
    return lookupPath(ctx.record, expr.slice("record.".length));
  }
  if (expr.startsWith("response.")) {
    return lookupPath(ctx.response, expr.slice("response.".length));
  }
  if (expr.startsWith("control.")) {
    return ctx.controls?.[expr.slice("control.".length)];
  }
  if (expr.startsWith("panel.")) {
    const key = expr.slice("panel.".length) as keyof ResourceIdentity;
    return ctx.panel?.[key];
  }
  if (expr.startsWith("input.")) {
    return lookupPath(ctx.input, expr.slice("input.".length));
  }
  if (expr.startsWith("option.")) {
    const key = expr.slice("option.".length);
    return ctx.option?.[key] ?? lookupPath(ctx.input, key);
  }
  if (expr.startsWith("connection.")) {
    const key = expr.slice("connection.".length) as keyof ConnectionFacts;
    return ctx.connection?.[key];
  }
  return undefined;
}

function lookupPath(source: unknown, path: string): unknown {
  let current = source;
  for (const segment of path.split(".")) {
    if (!segment) return undefined;
    if (!current || typeof current !== "object") return undefined;
    current = (current as Record<string, unknown>)[segment];
  }
  return current;
}

const LONE_TOKEN = /^\$\{([^}]+)\}$/;

export function resolveParams(
  params: Record<string, string> | undefined,
  ctx: ResolveContext,
): Record<string, string> {
  const out: Record<string, string> = {};
  for (const [key, template] of Object.entries(params ?? {})) {
    // Omit an unresolved single-token param; embedded tokens must resolve.
    const lone = template.match(LONE_TOKEN);
    if (lone) {
      const value = lookup(lone[1].trim(), ctx);
      if (value) out[key] = value;
      continue;
    }
    out[key] = template.includes("${") ? interpolate(template, ctx) : template;
  }
  return out;
}

export function resolveBody<T = unknown>(template: T, ctx: ResolveContext): T {
  if (typeof template === "string") {
    const lone = template.match(LONE_TOKEN);
    if (lone) {
      const expr = lone[1].trim();
      const value = lookupRaw(expr, ctx);
      if (value === undefined || value === "") {
        throw new Error(`Cannot resolve "\${${expr}}": no value in context`);
      }
      return value as T;
    }
    return (
      template.includes("${") ? interpolate(template, ctx) : template
    ) as T;
  }
  if (Array.isArray(template)) {
    return template.map((item) => resolveBody(item, ctx)) as T;
  }
  if (!template || typeof template !== "object") return template;
  const out: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(template)) {
    out[key] = resolveBody(value, ctx);
  }
  return out as T;
}

export function routePath(connectionId: string, routeId: string): string {
  return `${API_BASE}/connections/${connectionId}/x/${routeId}`;
}

export function queryParams(
  params: Record<string, string>,
  page?: PageRequest,
): URLSearchParams {
  const sp = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) sp.set(`p.${k}`, v);
  if (page) {
    if (page.cursor) sp.set("cursor", page.cursor);
    if (page.limit != null) sp.set("limit", String(page.limit));
    for (const [k, v] of Object.entries(page.filter ?? {})) {
      sp.set(k === "q" ? "filter" : `filter.${k}`, v);
    }
    for (const sort of page.sort ?? []) {
      sp.append("sort", `${sort.desc ? "-" : ""}${sort.field}`);
    }
    for (const f of page.where ?? []) {
      sp.set(`where.${f.field}`, `${f.op}:${f.value ?? ""}`);
    }
  }
  return sp;
}

function withQuery(base: string, sp: URLSearchParams): string {
  const qs = sp.toString();
  return qs ? `${base}?${qs}` : base;
}

export function routeURL(
  connectionId: string,
  routeId: string,
  ctx: ResolveContext = {},
  params: Record<string, string> = {},
): string {
  const resolved = withScope(connectionId, resolveParams(params, ctx));
  return withQuery(routePath(connectionId, routeId), queryParams(resolved));
}

async function getJSON<T>(
  url: string,
  signal?: AbortSignal,
  options?: RequestOptions,
): Promise<T> {
  const res = await apiFetch(url, { signal }, options);
  return (await res.json()) as T;
}

export async function fetchPage<T = unknown>(
  connectionId: string,
  ds: DataSource,
  ctx: ResolveContext = {},
  page?: PageRequest,
  signal?: AbortSignal,
  options?: RequestOptions,
): Promise<Page<T>> {
  const params = withScope(connectionId, resolveParams(ds.params, ctx));
  const url = withQuery(
    routePath(connectionId, ds.routeId),
    queryParams(params, page),
  );
  const result = await track(
    connectionId,
    getJSON<Page<T>>(url, signal, options),
  );
  return { ...result, items: result.items ?? [] };
}

export async function fetchDoc<T = unknown>(
  connectionId: string,
  ds: DataSource,
  ctx: ResolveContext = {},
  options?: RequestOptions,
): Promise<T> {
  const params = withScope(connectionId, resolveParams(ds.params, ctx));
  const url = withQuery(
    routePath(connectionId, ds.routeId),
    queryParams(params),
  );
  return track(connectionId, getJSON<T>(url, undefined, options));
}

export interface ActionResult {
  ok: boolean;
  [key: string]: unknown;
}

export interface UploadProgress {
  loaded: number;
  total: number;
  percent: number;
  indeterminate: boolean;
  // Every byte reached the gateway; it is now writing to the backend.
  processing?: boolean;
}

export interface UploadFilesOptions {
  onProgress?: (progress: UploadProgress) => void;
  signal?: AbortSignal;
  heldByCaller?: boolean;
}

export class UploadCancelledError extends Error {
  constructor() {
    super("Upload cancelled.");
    this.name = "UploadCancelledError";
  }
}

// CONFIRM_HEADER carries what the person typed to confirm a critical request;
// the gateway answers 428 without it.
export const CONFIRM_HEADER = "X-ShellCN-Confirm";

export interface ActionRequestOptions {
  signal?: AbortSignal;
  // confirmation is the phrase typed in the confirm dialog.
  confirmation?: string;
  // heldByCaller leaves a 428 to the caller, which confirms in its own dialog
  // (the action runner); otherwise the app-wide confirmation handler asks.
  heldByCaller?: boolean;
}

function confirmationHeaders(confirmation?: string): Record<string, string> {
  return confirmation
    ? { [CONFIRM_HEADER]: encodeURIComponent(confirmation) }
    : {};
}

// HeldRequest is a critical request the gateway held for its typed
// confirmation (428), with the gateway's prompt: the phrase and what runs.
export interface HeldRequest {
  connectionId: string;
  routeId: string;
  prompt: ConfirmPrompt;
}

// A ConfirmationHandler asks the person for the phrase, or null when they
// cancel.
export type ConfirmationHandler = (held: HeldRequest) => Promise<string | null>;

let confirmationHandler: ConfirmationHandler | null = null;

export function setConfirmationHandler(fn: ConfirmationHandler | null): void {
  confirmationHandler = fn;
}

// withConfirmation is the one place every route mutation answers a 428: it
// asks for the phrase and resends with it, so a route that becomes critical
// never strands a caller.
async function withConfirmation<T>(
  connectionId: string,
  routeId: string,
  opts: ActionRequestOptions,
  send: (confirmation?: string) => Promise<T>,
): Promise<T> {
  try {
    return await send(opts.confirmation);
  } catch (e) {
    if (
      opts.heldByCaller ||
      !confirmationHandler ||
      !(e instanceof ApiError) ||
      e.status !== 428 ||
      !e.confirmation
    )
      throw e;
    const phrase = await confirmationHandler({
      connectionId,
      routeId,
      prompt: e.confirmation,
    });
    if (phrase === null) throw e;
    return send(phrase);
  }
}

export async function runAction(
  connectionId: string,
  routeId: string,
  ctx: ResolveContext = {},
  body?: unknown,
  params: Record<string, string> = {},
  method = "POST",
  signal?: AbortSignal,
  opts: Omit<ActionRequestOptions, "signal"> = {},
): Promise<ActionResult> {
  const resolved = withScope(connectionId, resolveParams(params, ctx));
  const url = withQuery(
    routePath(connectionId, routeId),
    queryParams(resolved),
  );
  return track(
    connectionId,
    withConfirmation(connectionId, routeId, opts, (confirmation) =>
      apiFetch(url, {
        method,
        headers: {
          "Content-Type": "application/json",
          ...confirmationHeaders(confirmation),
        },
        body: JSON.stringify(body ?? {}),
        signal,
      }).then((res) => res.json() as Promise<ActionResult>),
    ),
  );
}

export async function callRoute<T = unknown>(
  connectionId: string,
  routeId: string,
  ctx: ResolveContext = {},
  body?: unknown,
  params: Record<string, string> = {},
  method = "POST",
  opts: ActionRequestOptions = {},
): Promise<T> {
  const resolved = withScope(connectionId, resolveParams(params, ctx));
  const url = withQuery(
    routePath(connectionId, routeId),
    queryParams(resolved),
  );
  const upper = method.toUpperCase();
  const mutates = upper !== "GET" && upper !== "HEAD";
  const res = await track(
    connectionId,
    withConfirmation(connectionId, routeId, opts, (confirmation) =>
      apiFetch(
        url,
        mutates
          ? {
              method: upper,
              headers: {
                "Content-Type": "application/json",
                ...confirmationHeaders(confirmation),
              },
              body: JSON.stringify(body ?? {}),
              signal: opts.signal,
            }
          : { method: upper, signal: opts.signal },
      ),
    ),
  );
  if (res.status === 204) return undefined as T;
  const text = await res.text();
  if (!text) return undefined as T;
  try {
    return JSON.parse(text) as T;
  } catch {
    return text as T;
  }
}

function isFile(value: unknown): value is File {
  return typeof File !== "undefined" && value instanceof File;
}

function bodyHasFile(body: unknown): boolean {
  if (isFile(body)) return true;
  if (Array.isArray(body)) return body.some(bodyHasFile);
  if (!body || typeof body !== "object") return false;
  return Object.values(body).some(bodyHasFile);
}

function appendFormValue(form: FormData, key: string, value: unknown): void {
  if (value === undefined || value === null) return;
  if (isFile(value)) {
    form.append(key, value, value.name);
    return;
  }
  if (Array.isArray(value)) {
    for (const item of value) appendFormValue(form, key, item);
    return;
  }
  if (typeof value === "object") {
    form.append(key, JSON.stringify(value));
    return;
  }
  form.append(key, String(value));
}

export async function runFormAction(
  connectionId: string,
  routeId: string,
  ctx: ResolveContext = {},
  body: Record<string, unknown> = {},
  params: Record<string, string> = {},
  method = "POST",
  opts: ActionRequestOptions = {},
): Promise<ActionResult> {
  if (!bodyHasFile(body)) {
    return runAction(
      connectionId,
      routeId,
      ctx,
      body,
      params,
      method,
      opts.signal,
      opts,
    );
  }
  const form = new FormData();
  for (const [key, value] of Object.entries(body)) {
    appendFormValue(form, key, value);
  }
  const res = await withConfirmation(
    connectionId,
    routeId,
    opts,
    (confirmation) =>
      apiFetch(routeURL(connectionId, routeId, ctx, params), {
        method,
        headers: confirmationHeaders(confirmation),
        body: form,
        signal: opts.signal,
      }),
  );
  return (await res.json()) as ActionResult;
}

export async function uploadFiles(
  connectionId: string,
  routeId: string,
  ctx: ResolveContext = {},
  files: File[],
  params: Record<string, string> = {},
  fieldName = "files",
  options: UploadFilesOptions = {},
): Promise<ActionResult> {
  const body = new FormData();
  for (const file of files) body.append(fieldName, file, file.name);
  const url = routeURL(connectionId, routeId, ctx, params);
  const onProgress = options.onProgress;
  if (onProgress) {
    return track(
      connectionId,
      withConfirmation(connectionId, routeId, options, (confirmation) =>
        uploadForm(
          url,
          body,
          onProgress,
          options.signal,
          confirmationHeaders(confirmation),
        ),
      ),
    );
  }
  try {
    const res = await withConfirmation(
      connectionId,
      routeId,
      options,
      (confirmation) =>
        apiFetch(url, {
          method: "POST",
          headers: confirmationHeaders(confirmation),
          body,
          signal: options.signal,
        }),
    );
    return (await res.json()) as ActionResult;
  } catch (e) {
    if (options.signal?.aborted) throw new UploadCancelledError();
    throw e;
  }
}

function progress(
  loaded: number,
  total: number,
  indeterminate = total <= 0,
): UploadProgress {
  return {
    loaded,
    total,
    indeterminate,
    percent: indeterminate
      ? 0
      : Math.min(100, Math.round((loaded / total) * 100)),
  };
}

function parseActionResult(body: string): ActionResult {
  if (!body) return { ok: true };
  return JSON.parse(body) as ActionResult;
}

// XHR rather than fetch: fetch still has no upload progress events.
function uploadForm(
  url: string,
  body: FormData,
  onProgress: (progress: UploadProgress) => void,
  signal?: AbortSignal,
  headers: Record<string, string> = {},
): Promise<ActionResult> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(new UploadCancelledError());
      return;
    }
    const xhr = new XMLHttpRequest();
    let lastTotal = 0;
    const abort = () => xhr.abort();
    signal?.addEventListener("abort", abort, { once: true });
    const settle = () => signal?.removeEventListener("abort", abort);
    xhr.open("POST", url, true);
    const csrf = getCsrfToken();
    if (csrf) xhr.setRequestHeader("X-CSRF-Token", csrf);
    for (const [name, value] of Object.entries(headers))
      xhr.setRequestHeader(name, value);
    xhr.upload.onprogress = (event) => {
      lastTotal = event.lengthComputable ? event.total : 0;
      onProgress(
        progress(
          event.loaded,
          event.lengthComputable ? event.total : 0,
          !event.lengthComputable,
        ),
      );
    };
    xhr.upload.onload = () => {
      onProgress({
        ...progress(lastTotal, lastTotal, true),
        processing: true,
      });
    };
    xhr.onabort = () => {
      settle();
      reject(new UploadCancelledError());
    };
    xhr.onloadend = settle;
    xhr.onload = () => {
      const authRequired =
        xhr.getResponseHeader("X-ShellCN-Auth") === "required";
      if (xhr.status < 200 || xhr.status >= 300) {
        const err = apiErrorFromResponse(
          xhr.status,
          xhr.statusText,
          xhr.responseText,
          authRequired,
        );
        reportApiError(err);
        reject(err);
        return;
      }
      onProgress(
        lastTotal > 0 ? progress(lastTotal, lastTotal) : progress(1, 1),
      );
      try {
        resolve(parseActionResult(xhr.responseText));
      } catch {
        reject(new ApiError(xhr.status, "Invalid upload response"));
      }
    };
    xhr.onerror = () => {
      const err = new ApiError(0, "Network error. Is the gateway reachable?");
      reportApiError(err);
      reject(err);
    };
    xhr.send(body);
  });
}

// How long a hidden download frame keeps listening for an error page. A large
// selection can take a while to plan before the server answers.
const DOWNLOAD_FRAME_TTL = 10 * 60_000;

export interface RouteDownloadOptions {
  onError?: (error: ApiError) => void;
}

/**
 * Downloads a route's file result through the browser's download manager, so
 * nothing is buffered in the tab. The route invocation (params and body) is
 * captured in a single-use ticket and replayed as a GET in a hidden frame; a
 * frame only loads a document when the server answered with an error instead
 * of an attachment.
 */
export async function downloadRoute(
  connectionId: string,
  routeId: string,
  ctx: ResolveContext = {},
  params: Record<string, string> = {},
  body?: unknown,
  options: RouteDownloadOptions = {},
): Promise<void> {
  const resolved = withScope(connectionId, resolveParams(params, ctx));
  const res = await track(
    connectionId,
    apiFetch(`${API_BASE}/connections/${connectionId}/downloads`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ routeId, params: resolved, body }),
    }),
  );
  const { ticket } = (await res.json()) as { ticket: string };
  downloadInFrame(
    `${API_BASE}/connections/${connectionId}/downloads?ticket=${encodeURIComponent(ticket)}`,
    options,
  );
}

// downloadInFrame opens a ticketed download in a hidden frame, so the browser's
// download manager writes it to disk.
function downloadInFrame(url: string, options: RouteDownloadOptions): void {
  const frame = document.createElement("iframe");
  frame.hidden = true;
  frame.setAttribute("aria-hidden", "true");
  const cleanup = () => frame.remove();
  const timer = window.setTimeout(cleanup, DOWNLOAD_FRAME_TTL);
  // A started download leaves the frame's document empty (WebKit still fires
  // load for an attachment); only an error page has a body to report.
  frame.addEventListener("load", () => {
    let text: string | null = null;
    try {
      text = frame.contentDocument?.body?.textContent ?? "";
    } catch {
      // A cross-origin error page is unreadable; report it generically.
    }
    if (text !== null && !text.trim()) return;
    window.clearTimeout(timer);
    cleanup();
    options.onError?.(apiErrorFromResponse(400, "Download failed", text ?? ""));
  });
  frame.src = url;
  document.body.appendChild(frame);
}

export type StreamedExportFormat = "csv" | "ndjson" | "json";

export interface StreamedExportSpec {
  format: StreamedExportFormat;
  columns: string[];
  // The columns holding JSON documents, written as documents.
  jsonColumns?: string[];
  name: string;
  maxRows?: number;
}

export type StreamedExportOutcome =
  "complete" | "truncated" | "aborted" | "failed";

export interface StreamedExportStatus {
  id: string;
  state: "preparing" | "running" | "done";
  rows: number;
  maxRows: number;
  outcome?: StreamedExportOutcome;
  error?: string;
  // An offset-paged source changed its total during the export.
  changed?: boolean;
}

function exportsPath(connectionId: string): string {
  return `${API_BASE}/connections/${connectionId}/exports`;
}

/**
 * Starts a server-side export of every row a list data source yields for the
 * given filter and sort, and downloads it through the browser's download
 * manager. Returns the export's id, for its status and cancel.
 */
export async function startStreamedExport(
  connectionId: string,
  ds: DataSource,
  ctx: ResolveContext,
  page: Omit<PageRequest, "cursor" | "limit">,
  spec: StreamedExportSpec,
  options: RouteDownloadOptions = {},
): Promise<string> {
  const params = withScope(connectionId, resolveParams(ds.params, ctx));
  const query = queryParams(params, page).toString();
  const res = await track(
    connectionId,
    apiFetch(exportsPath(connectionId), {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ routeId: ds.routeId, query, ...spec }),
    }),
  );
  const { id, ticket } = (await res.json()) as { id: string; ticket: string };
  downloadInFrame(
    `${exportsPath(connectionId)}?ticket=${encodeURIComponent(ticket)}`,
    options,
  );
  return id;
}

export function streamedExportStatus(
  connectionId: string,
  id: string,
  signal?: AbortSignal,
): Promise<StreamedExportStatus> {
  return getJSON<StreamedExportStatus>(
    `${exportsPath(connectionId)}/${encodeURIComponent(id)}`,
    signal,
  );
}

export async function cancelStreamedExport(
  connectionId: string,
  id: string,
): Promise<void> {
  await apiFetch(`${exportsPath(connectionId)}/${encodeURIComponent(id)}`, {
    method: "DELETE",
  });
}

async function requestTicket(
  connectionId: string,
  routeId: string,
  params: Record<string, string>,
): Promise<string> {
  const res = await apiFetch(
    `${API_BASE}/connections/${connectionId}/tickets`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ routeId, params }),
    },
  );
  const { ticket } = (await res.json()) as { ticket: string };
  return ticket;
}

function streamUrl(
  connectionId: string,
  routeId: string,
  params: Record<string, string>,
  ticket: string,
): string {
  const proto = location.protocol === "https:" ? "wss:" : "ws:";
  const sp = queryParams(params);
  sp.set("ticket", ticket);
  return `${proto}//${location.host}${routePath(connectionId, routeId)}?${sp.toString()}`;
}

export interface StreamHandle {
  key: string;
  url: string;
}

export function channelKey(
  connectionId: string,
  ds: DataSource,
  ctx: ResolveContext = {},
): string {
  const params = withScope(connectionId, resolveParams(ds.params, ctx));
  return `${connectionId}:${ds.routeId}:${new URLSearchParams(params).toString()}`;
}

export async function prepareStream(
  connectionId: string,
  ds: DataSource,
  ctx: ResolveContext = {},
): Promise<StreamHandle> {
  const params = withScope(connectionId, resolveParams(ds.params, ctx));
  const ticket = await requestTicket(connectionId, ds.routeId, params);
  const key = channelKey(connectionId, ds, ctx);
  return { key, url: streamUrl(connectionId, ds.routeId, params, ticket) };
}

const SYNCED_FRAME = "synced";

export interface WatchOptions {
  socketFactory?: (url: string) => SocketLike;
  // First reconnect delay; it doubles on each failed attempt up to
  // maxReconnectMs, with ±20% jitter so many tabs don't reconnect in lockstep.
  // It resets only once a socket has carried a frame or stayed open stableMs:
  // a server that accepts and closes at once still backs off.
  reconnectMs?: number;
  maxReconnectMs?: number;
  stableMs?: number;
  random?: () => number;
  // Called when whatever the events maintain must be reloaded: events may have
  // been missed. For a synced watch that is each "synced" frame (first open
  // and every reopen, once the stream is live); otherwise a reopen after a drop.
  onResync?: () => void;
  // Called once when the watch gives up because retrying can't succeed: the
  // server ended access or refused the stream. reason is the server's words.
  onEnded?: (reason: string) => void;
}

export function watch(
  connectionId: string,
  ds: DataSource,
  ctx: ResolveContext,
  onEvent: (ev: ResourceEvent) => void,
  opts: WatchOptions = {},
): () => void {
  const factory =
    opts.socketFactory ?? ((url: string) => new WebSocket(url) as SocketLike);
  const reconnectMs = opts.reconnectMs ?? 2000;
  const maxReconnectMs = opts.maxReconnectMs ?? 30_000;
  const stableMs = opts.stableMs ?? 10_000;
  const random = opts.random ?? Math.random;
  let delay = reconnectMs;
  let stopped = false;
  let socket: SocketLike | null = null;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let stableTimer: ReturnType<typeof setTimeout> | undefined;
  let dropped = false;

  function end(reason: string): void {
    if (stopped) return;
    stopped = true;
    opts.onEnded?.(reason);
  }

  function markStable(): void {
    clearTimeout(stableTimer);
    stableTimer = undefined;
    delay = reconnectMs;
  }

  async function connect(): Promise<void> {
    if (stopped) return;
    timer = undefined;
    try {
      const { url } = await prepareStream(connectionId, ds, ctx);
      if (stopped) return;
      socket?.close();
      const current = factory(url);
      socket = current;
      // A replaced socket can still fire a late close or error; acting on it
      // would open a second socket that stop() no longer reaches.
      const onDrop = (ev?: unknown) => {
        if (socket !== current) return;
        clearTimeout(stableTimer);
        stableTimer = undefined;
        dropped = true;
        // Access ended or the request is refused: retrying can't succeed.
        const close = ev as { code?: number; reason?: string } | undefined;
        if (isFinalCloseCode(close?.code)) {
          end(close?.reason || `The server ended the stream (${close?.code}).`);
          return;
        }
        scheduleReconnect();
      };
      current.addEventListener("open", () => {
        if (socket !== current) return;
        clearTimeout(stableTimer);
        stableTimer = setTimeout(markStable, stableMs);
        if (!dropped || ds.synced) return;
        dropped = false;
        opts.onResync?.();
      });
      current.addEventListener("message", (ev) => {
        if (socket !== current) return;
        if (stableTimer) markStable();
        let frame: ResourceEvent;
        try {
          frame = JSON.parse((ev as { data: string }).data) as ResourceEvent;
        } catch {
          return;
        }
        if ((frame.type as string) === SYNCED_FRAME) {
          opts.onResync?.();
          return;
        }
        onEvent(frame);
      });
      current.addEventListener("close", onDrop);
      current.addEventListener("error", onDrop);
    } catch (e) {
      dropped = true;
      if (e instanceof ApiError && isFinalHttpFailure(e.status)) {
        end(e.message);
        return;
      }
      scheduleReconnect();
    }
  }

  function scheduleReconnect(): void {
    if (stopped || timer) return;
    timer = setTimeout(connect, delay * (0.8 + 0.4 * random()));
    delay = Math.min(delay * 2, maxReconnectMs);
  }

  void connect();

  return () => {
    stopped = true;
    if (timer) clearTimeout(timer);
    clearTimeout(stableTimer);
    socket?.close();
  };
}
