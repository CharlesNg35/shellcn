import { useBusyAction } from "@/composables/useBusyAction";
import { computed, onUnmounted, ref, shallowRef, watch, type Ref } from "vue";
import { useIntervalFn } from "@vueuse/core";
import { runAction } from "@/api/dataSource";
import type { RecordQueryRun } from "@/api/queryHistory";
import { useNotify } from "@/composables/useNotify";
import { useStream } from "@/composables/useStream";
import type { DataSource, QueryEditorConfig } from "@/types/projection";
import type { ResolveContext } from "@/api/dataSource";
import { useCloseGuard } from "../core/closeGuard";
import { instanceStreamSuffix } from "../shared/streamInstance";
import type { QueryFailure } from "./QueryResultsArea.vue";
import {
  buildRunRequest,
  frameMarks,
  ranText,
  type RunMode,
  type RunRequest,
} from "./runRequest";
import {
  answersRequest,
  elapsedLabel,
  appendPage,
  dropCursor,
  newRequestId,
  statementResults,
  type QueryFrame,
  type QueryPlan,
  type QueryStreamInfo,
  type StatementResult,
} from "./queryResults";
import type { QueryCodeEditor } from "./useQueryCodeEditor";

interface Options {
  connectionId: string;
  source: DataSource | undefined;
  ctx: ResolveContext;
  panelKey?: string;
  config: Ref<QueryEditorConfig | undefined>;
  query: Ref<string>;
  baselineQuery: Ref<string>;
  editor: QueryCodeEditor;
  record: (run: Omit<RecordQueryRun, "scope">) => Promise<void>;
}

type Pending = RunRequest & {
  requestId: string;
  mode: RunMode | "more";
  text: string;
  resultCursor?: string;
};

const CONFIRM_FALLBACK =
  "This operation requires confirmation before it can run.";

// useQueryRun owns a query panel's stream and its run lifecycle: sending a
// request, matching the answer to it, the transaction it may leave open, the
// confirmation round-trip and cancel.
export function useQueryRun(opts: Options) {
  const { editor, config } = opts;
  const notify = useNotify();
  // Results are replaced whole, never patched, so rows stay plain arrays.
  const results = shallowRef<StatementResult[]>([]);
  const plan = ref<QueryPlan | null>(null);
  const failure = ref<QueryFailure | null>(null);
  const activeTab = ref("");
  const pending = ref<Pending | null>(null);
  const inTransaction = ref(false);
  const transactionPrepared = ref(false);
  const cancelling = ref(false);
  const running = ref(false);
  const runningSince = ref(0);
  const now = ref(Date.now());
  const drainedRows = ref<number | null>(null);
  const errorLocation = ref<{ from: number; to: number } | null>(null);
  const pendingConfirmation = ref(false);
  const confirmationMessage = ref("");
  const { busy: reconnecting, run: reconnect } = useBusyAction(() =>
    reconnectStream(),
  );
  const streamInfo = ref<QueryStreamInfo | null>(null);
  const manualCommit = ref(false);
  let lastRequest: (RunRequest & { mode: RunMode }) | null = null;

  const runningFor = computed(() =>
    running.value
      ? elapsedLabel(Math.max(0, now.value - runningSince.value))
      : "",
  );
  const drainStatus = computed(() => {
    if (drainedRows.value === null) return "";
    const kept = results.value.at(-1)?.rows.length ?? 0;
    return `Showing ${kept.toLocaleString()} rows · discarding the rest… (${drainedRows.value.toLocaleString()} read)`;
  });

  const { pause: stopClock, resume: startClock } = useIntervalFn(
    () => (now.value = Date.now()),
    100,
    { immediate: false },
  );

  function setInTransaction(open: boolean, prepared = false): void {
    inTransaction.value = open;
    transactionPrepared.value = open && prepared;
  }

  function stopRunning(): void {
    pending.value = null;
    running.value = false;
    cancelling.value = false;
    drainedRows.value = null;
    stopClock();
  }

  function fail(message: string): void {
    failure.value = { message };
    activeTab.value = "error";
  }

  function showMarks(frame: QueryFrame, base: number): void {
    editor.setMarks(frameMarks(frame, base));
    const r = frame.errorRange ?? frame.statementRange;
    errorLocation.value = r ? { from: r.from + base, to: r.to + base } : null;
  }

  function lastTab(): string {
    return results.value.length ? `r${results.value.length - 1}` : "";
  }

  function onError(
    frame: QueryFrame & { error: string },
    request: Pending | null,
    elapsed: number,
  ): void {
    results.value = frame.statements?.length
      ? statementResults({ statements: frame.statements })
      : [];
    plan.value = null;
    pendingConfirmation.value = frame.requiresConfirmation === true;
    confirmationMessage.value = frame.confirmMessage ?? CONFIRM_FALLBACK;
    if (pendingConfirmation.value) {
      failure.value = null;
      activeTab.value = lastTab();
      return;
    }
    const index = frame.statementIndex;
    const r = frame.statementRange;
    failure.value = {
      message: frame.error,
      statementNumber:
        index != null && (index > 0 || request?.mode === "all")
          ? index + 1
          : undefined,
      statement:
        request && r
          ? request.text.slice(r.from + request.base, r.to + request.base)
          : undefined,
      located: Boolean(frame.errorRange ?? frame.statementRange),
    };
    // Rows kept from the statement that failed stay in front, under the error.
    const partial = index != null && results.value.length > index;
    activeTab.value = partial ? `r${index}` : "error";
    showMarks(frame, request?.base ?? 0);
    if (request && request.mode !== "explain" && request.mode !== "analyze") {
      void opts.record({
        query: ranText(request.text, frame, request),
        status: /cancel/i.test(frame.error) ? "cancelled" : "error",
        elapsedMs: elapsed,
        statements: (frame.statements?.length ?? 0) + 1,
      });
    }
  }

  function onResult(
    frame: QueryFrame,
    request: Pending | null,
    elapsed: number,
  ): void {
    if (request?.mode === "tx") {
      const committed = /^\s*commit/i.test(request.query);
      notify.success(
        committed ? "Transaction committed" : "Transaction rolled back",
      );
      return;
    }
    failure.value = null;
    pendingConfirmation.value = false;
    confirmationMessage.value = "";
    showMarks(frame, request?.base ?? 0);
    if (frame.plan) {
      plan.value = frame.plan;
      results.value = [];
      activeTab.value = "plan";
      return;
    }
    plan.value = null;
    results.value = statementResults(frame);
    activeTab.value = lastTab();
    if (frame.notice) notify.warn("Transaction committed", frame.notice);
    if (!request) return;
    void opts.record({
      query: ranText(request.text, frame, request),
      status: "ok",
      elapsedMs: elapsed,
      rowCount: results.value.reduce(
        (n, r) => n + (r.rowCount ?? r.rows.length),
        0,
      ),
      statements: results.value.length,
    });
  }

  function onPage(frame: QueryFrame, cursor: string): void {
    const page = frame.statements?.[0];
    if (frame.error || !page) {
      results.value = dropCursor(results.value, cursor);
      notify.error("Could not load more rows", frame.error);
      return;
    }
    results.value = appendPage(results.value, cursor, page);
  }

  // fetchMore reads the next page of a result whose rows the server left in
  // a cursor.
  function fetchMore(cursor: string): void {
    if (running.value || status.value !== "open") return;
    const requestId = newRequestId();
    pending.value = {
      query: "",
      base: 0,
      requestId,
      mode: "more",
      text: opts.query.value,
      resultCursor: cursor,
    };
    running.value = true;
    runningSince.value = Date.now();
    now.value = runningSince.value;
    startClock();
    if (!send(JSON.stringify({ requestId, fetchMore: cursor }))) {
      stopRunning();
      fail("The query stream is not ready. Reconnect and try again.");
    }
  }

  function onFrame(raw: string): void {
    let frame: QueryFrame;
    try {
      frame = JSON.parse(raw) as QueryFrame;
    } catch {
      return;
    }
    if (frame.info) {
      streamInfo.value = frame.info;
      if (!frame.info.transactions) manualCommit.value = false;
      return;
    }
    const request = pending.value;
    if (!answersRequest(frame, request?.requestId ?? null)) return;
    if (frame.progress) {
      results.value = statementResults(frame);
      activeTab.value = lastTab();
      drainedRows.value = frame.rowsRead ?? 0;
      return;
    }
    const elapsed = runningSince.value ? Date.now() - runningSince.value : 0;
    stopRunning();
    setInTransaction(
      frame.inTransaction === true,
      frame.transactionPrepared === true,
    );
    // A cursor lives only as long as its transaction.
    if (!inTransaction.value && results.value.some((r) => r.cursor)) {
      results.value = results.value.map((r) =>
        r.cursor ? { ...r, cursor: undefined } : r,
      );
    }
    if (request?.mode === "more") {
      onPage(frame, request.resultCursor ?? "");
      return;
    }
    if (frame.error && request?.mode === "tx") {
      notify.error("Could not end the transaction", frame.error);
    } else if (frame.error)
      onError({ ...frame, error: frame.error }, request, elapsed);
    else onResult(frame, request, elapsed);
  }

  const {
    status,
    error: streamError,
    send,
    reconnect: reconnectStream,
  } = useStream(opts.connectionId, opts.source, opts.ctx, onFrame, {
    keySuffix: instanceStreamSuffix(opts.panelKey),
    replayLimit: 1,
    keepLive: () => inTransaction.value,
  });

  // A dropped stream takes its pinned database connection with it: the pending
  // request gets no answer and an open transaction is rolled back by the server.
  watch(status, (next) => {
    if (next === "open" || (!pending.value && !inTransaction.value)) return;
    const lostTransaction = inTransaction.value;
    const lostPrepared = transactionPrepared.value;
    stopRunning();
    setInTransaction(false);
    fail(
      lostPrepared
        ? "The connection to the database was lost; the prepared transaction stays on the server until it is committed or rolled back."
        : lostTransaction
          ? "The connection to the database was lost; the open transaction was rolled back."
          : "The connection to the database was lost before the query finished.",
    );
  });

  function dispatch(req: RunRequest, mode: RunMode, confirm: boolean): void {
    const requestId = newRequestId();
    pending.value = { ...req, requestId, mode, text: opts.query.value };
    lastRequest = { ...req, mode };
    running.value = true;
    runningSince.value = Date.now();
    now.value = runningSince.value;
    startClock();
    drainedRows.value = null;
    pendingConfirmation.value = false;
    const payload: Record<string, unknown> = {
      query: req.query,
      confirm,
      requestId,
    };
    if (req.cursor !== undefined) payload.cursor = req.cursor;
    if (req.explain) payload.explain = req.explain;
    if (manualCommit.value && streamInfo.value?.transactions) {
      payload.manualCommit = true;
    }
    if (!send(JSON.stringify(payload))) {
      stopRunning();
      fail("The query stream is not ready. Reconnect and try again.");
    }
  }

  function run(mode: RunMode = "run"): void {
    if (running.value) return;
    if (status.value !== "open") {
      fail("The query stream is not connected yet.");
      return;
    }
    editor.sync();
    const text = opts.query.value;
    if (!text.trim()) return;
    opts.baselineQuery.value = text;
    const req = buildRunRequest(
      text,
      editor.selection(),
      mode,
      config.value?.runAtCursor === true,
    );
    if (!req.query.trim()) return;
    editor.setMarks([]);
    dispatch(req, mode, false);
  }

  // endTransaction commits or rolls back the open transaction, keeping the
  // results on screen.
  function endTransaction(action: "commit" | "rollback"): void {
    if (running.value || !inTransaction.value || status.value !== "open")
      return;
    dispatch(
      { query: action === "commit" ? "COMMIT" : "ROLLBACK", base: 0 },
      "tx",
      true,
    );
  }

  function confirmExecution(): void {
    pendingConfirmation.value = false;
    if (!lastRequest || status.value !== "open") return;
    dispatch(lastRequest, lastRequest.mode, true);
  }

  // The server answers a cancelled request with its own error frame, which is
  // what ends the running state.
  async function cancel(): Promise<void> {
    const routeId = config.value?.cancelRouteId;
    const requestId = pending.value?.requestId;
    if (!routeId || !requestId) return;
    cancelling.value = true;
    try {
      await runAction(
        opts.connectionId,
        routeId,
        opts.ctx,
        { requestId },
        config.value?.cancelParams ?? opts.source?.params ?? {},
        "POST",
      );
    } catch (e) {
      cancelling.value = false;
      failure.value = { message: (e as Error).message };
    }
  }

  function locateError(): void {
    if (errorLocation.value) editor.focusAt(errorLocation.value.from);
  }

  // clear forgets the last run's output, as after switching database.
  function clear(): void {
    results.value = [];
    plan.value = null;
    failure.value = null;
    pendingConfirmation.value = false;
    confirmationMessage.value = "";
    editor.setMarks([]);
  }

  function reset(): void {
    stopRunning();
    clear();
  }

  // Unsaved query text alone does not hold the tab: only work that closing
  // would lose or leave behind on the server does.
  useCloseGuard(() => {
    if (transactionPrepared.value)
      return "The query editor has a prepared transaction; it stays on the server until it is committed or rolled back.";
    if (inTransaction.value)
      return "The query editor has an open transaction that will be rolled back.";
    return null;
  });

  onUnmounted(() => {
    if (transactionPrepared.value) {
      notify.warn(
        "Prepared transaction left on the server",
        "The query tab was closed; commit or roll the prepared transaction back with XA COMMIT or XA ROLLBACK.",
      );
    } else if (inTransaction.value) {
      notify.warn(
        "Open transaction rolled back",
        "The query tab was closed while a transaction was open.",
      );
    }
    setInTransaction(false);
    stopClock();
  });

  return {
    results,
    plan,
    failure,
    activeTab,
    running,
    cancelling,
    inTransaction,
    runningFor,
    drainStatus,
    pendingConfirmation,
    confirmationMessage,
    status,
    streamError,
    reconnecting,
    streamInfo,
    manualCommit,
    reconnect,
    run,
    fetchMore,
    endTransaction,
    confirmExecution,
    cancel,
    locateError,
    clear,
    reset,
  };
}
