<script setup lang="ts">
import {
  computed,
  nextTick,
  onMounted,
  onUnmounted,
  reactive,
  ref,
  watch,
} from "vue";
import { useIntervalFn } from "@vueuse/core";
import Button from "primevue/button";
import Dialog from "primevue/dialog";
import { fetchDoc, interpolate, runAction } from "@/api/dataSource";
import { exportMatrix } from "../shared/exportData";
import type { DataSource, QueryEditorConfig } from "@/types/projection";
import { useStream } from "@/composables/useStream";
import type { PanelProps } from "../core/types";
import SkeletonList from "@/components/SkeletonList.vue";
import StreamStatusBar from "./StreamStatusBar.vue";
import { useTheme } from "@/composables/useTheme";
import type { CodeMirrorCompletion, CodeMirrorEditor } from "@/codemirror";
import { useDirtyGuard } from "../shared/useDirtyGuard";
import { useAliveGuard } from "@/composables/panelLifecycle";
import { instanceStreamSuffix } from "../shared/streamInstance";
import { useNotify } from "@/composables/useNotify";
import { useCloseGuard } from "../core/closeGuard";
import QueryToolbar from "../query/QueryToolbar.vue";
import QueryResultsArea, {
  type QueryFailure,
} from "../query/QueryResultsArea.vue";
import QueryHistoryDrawer from "../query/QueryHistoryDrawer.vue";
import QuerySaveDialog from "../query/QuerySaveDialog.vue";
import { useQueryContext } from "../query/useQueryContext";
import { useQueryHistory } from "../query/useQueryHistory";
import {
  MAX_EDITOR_HEIGHT,
  MIN_EDITOR_HEIGHT,
  useEditorResize,
} from "../query/useEditorResize";
import { canFormat, formatQuery } from "../query/formatQuery";
import { QUERY_KEYS, shortcutLabel } from "../query/queryShortcuts";
import {
  buildRunRequest,
  frameMarks,
  ranText,
  type RunMode,
  type RunRequest,
} from "../query/runRequest";
import {
  answersRequest,
  elapsedLabel,
  newRequestId,
  statementResults,
  type QueryFrame,
  type QueryPlan,
  type StatementResult,
  type TextRange,
} from "../query/queryResults";
import type { QueryHistoryItem, SavedQuery } from "@/api/queryHistory";

const props = defineProps<PanelProps>();
const queryConfig = computed(
  () => props.config as QueryEditorConfig | undefined,
);
const ctx = { resource: props.resource, record: props.record };

function initialQuery(): string {
  const raw = queryConfig.value?.initialQuery ?? "";
  try {
    return interpolate(raw, ctx);
  } catch {
    return raw;
  }
}

const query = ref(initialQuery());
const baselineQuery = ref(query.value);
const results = ref<StatementResult[]>([]);
const plan = ref<QueryPlan | null>(null);
const failure = ref<QueryFailure | null>(null);
const activeTab = ref("");
const pending = ref<
  (RunRequest & { requestId: string; mode: RunMode; text: string }) | null
>(null);
const inTransaction = ref(false);
const transactionPrepared = ref(false);
const cancelling = ref(false);
const running = ref(false);
const runningSince = ref(0);
const now = ref(Date.now());
const drainedRows = ref<number | null>(null);
const errorLocation = ref<{ from: number; to: number } | null>(null);
const hasSelection = ref(false);
const container = ref<HTMLElement | null>(null);
const editorLoading = ref(true);
const useFallback = ref(false);
const reconnecting = ref(false);
const pendingConfirmation = ref(false);
const confirmationMessage = ref("");
const historyOpen = ref(false);
const saveOpen = ref(false);
const saveText = ref("");
const saveDialog = ref<{ fail: (m: string) => void } | null>(null);
const completionItems = ref<CodeMirrorCompletion[]>([]);
let editor: CodeMirrorEditor | null = null;
let codeMirror: typeof import("@/codemirror") | null = null;
let completionRequest = 0;
let lastRequest: (RunRequest & { mode: RunMode }) | null = null;
const { isDark } = useTheme();
const notify = useNotify();

const editorLanguage = computed(
  () => queryConfig.value?.language ?? "plaintext",
);
const editorLabel = computed(() => queryConfig.value?.label ?? "Editor");
const executeLabel = computed(
  () => queryConfig.value?.executeLabel ?? "Execute",
);
const cancelLabel = computed(() => queryConfig.value?.cancelLabel ?? "Cancel");
const emptyText = computed(
  () => queryConfig.value?.emptyText ?? "Execute to see results.",
);
const canExport = computed(() => queryConfig.value?.exportable === true);
const canCancel = computed(() => Boolean(queryConfig.value?.cancelRouteId));
const runAtCursor = computed(() => queryConfig.value?.runAtCursor === true);
const canExplain = computed(() => queryConfig.value?.explain === true);
const formattable = computed(() => canFormat(editorLanguage.value));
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

// Pickers (database, schema, …) re-parameterize a copy of the source.
const controls = computed(() => queryConfig.value?.controls ?? []);
const context = useQueryContext(
  props.connectionId,
  controls,
  props.source,
  ctx,
);
const liveSource = reactive<DataSource>({
  routeId: props.source?.routeId ?? "",
  method: props.source?.method,
  params: { ...(props.source?.params ?? {}) },
});

function scopeKey(): string {
  const parts = [props.source?.routeId ?? ""];
  for (const ctrl of controls.value)
    parts.push(context.values[ctrl.param] ?? "");
  return parts.join("|");
}

function scopeLabel(scope: string): string {
  return scope.split("|").slice(1).filter(Boolean).join(" · ");
}

const history = useQueryHistory(props.connectionId, historyOpen);
watch(
  () => scopeKey(),
  (key) => history.setScope(key),
  { immediate: true },
);

const editorResize = useEditorResize("shellcn:query-editor:height");
const editorHeight = editorResize.height;
watch(editorHeight, async () => {
  await nextTick();
  editor?.view.requestMeasure();
});

function setInTransaction(open: boolean, prepared = false): void {
  inTransaction.value = open;
  transactionPrepared.value = open && prepared;
}

function syncQueryFromEditor(): void {
  if (editor) query.value = codeMirror?.editorValue(editor) ?? query.value;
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

const { confirmBeforeDiscard } = useDirtyGuard({
  isDirty: () => query.value !== baselineQuery.value,
  header: "Discard unsaved query changes?",
  message: "The current query has unsaved changes. Discard them and continue?",
});

function runExport(result: StatementResult, format: "csv" | "json"): void {
  exportMatrix(
    props.source?.routeId ?? "query",
    result.columns,
    result.rows,
    format,
  );
}

function stopRunning(): void {
  pending.value = null;
  running.value = false;
  cancelling.value = false;
  drainedRows.value = null;
  stopClock();
}

function showMarks(frame: QueryFrame, base: number): void {
  codeMirror?.setEditorMarks(editor, frameMarks(frame, base));
  const r: TextRange | undefined = frame.errorRange ?? frame.statementRange;
  errorLocation.value = r ? { from: r.from + base, to: r.to + base } : null;
}

function failedStatement(
  frame: QueryFrame,
  request: { text: string; base: number },
): string | undefined {
  const r = frame.statementRange;
  if (!r) return undefined;
  return request.text.slice(r.from + request.base, r.to + request.base);
}

function onFrame(raw: string): void {
  let frame: QueryFrame;
  try {
    frame = JSON.parse(raw) as QueryFrame;
  } catch {
    return;
  }
  const request = pending.value;
  if (!answersRequest(frame, request?.requestId ?? null)) return;
  if (frame.progress) {
    results.value = statementResults(frame);
    activeTab.value = `r${results.value.length - 1}`;
    drainedRows.value = frame.rowsRead ?? 0;
    return;
  }
  const elapsed = runningSince.value ? Date.now() - runningSince.value : 0;
  stopRunning();
  setInTransaction(
    frame.inTransaction === true,
    frame.transactionPrepared === true,
  );
  const base = request?.base ?? 0;
  if (frame.error) {
    results.value = frame.statements?.length
      ? statementResults({ statements: frame.statements })
      : [];
    plan.value = null;
    pendingConfirmation.value = frame.requiresConfirmation === true;
    confirmationMessage.value =
      frame.confirmMessage ??
      "This operation requires confirmation before it can run.";
    if (pendingConfirmation.value) {
      failure.value = null;
      activeTab.value = results.value.length
        ? `r${results.value.length - 1}`
        : "";
      return;
    }
    const index = frame.statementIndex;
    failure.value = {
      message: frame.error,
      statementNumber:
        index != null && (index > 0 || request?.mode === "all")
          ? index + 1
          : undefined,
      statement: request ? failedStatement(frame, request) : undefined,
      located: Boolean(frame.errorRange ?? frame.statementRange),
    };
    // Rows kept from the statement that failed stay in front, under the error.
    const partial = index != null && results.value.length > index;
    activeTab.value = partial ? `r${index}` : "error";
    showMarks(frame, base);
    if (request && request.mode !== "explain" && request.mode !== "analyze") {
      void history.record({
        query: ranText(request.text, frame, request),
        status: /cancel/i.test(frame.error) ? "cancelled" : "error",
        elapsedMs: elapsed,
        statements: (frame.statements?.length ?? 0) + 1,
      });
    }
    return;
  }
  failure.value = null;
  pendingConfirmation.value = false;
  confirmationMessage.value = "";
  showMarks(frame, base);
  if (frame.plan) {
    plan.value = frame.plan;
    results.value = [];
    activeTab.value = "plan";
    return;
  }
  plan.value = null;
  results.value = statementResults(frame);
  activeTab.value = `r${results.value.length - 1}`;
  if (request) {
    void history.record({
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
}

const {
  status,
  error: streamError,
  send,
  reconnect,
} = useStream(
  props.connectionId,
  props.source ? liveSource : undefined,
  ctx,
  onFrame,
  {
    keySuffix: instanceStreamSuffix(props.panelKey),
    replayLimit: 1,
    keepLive: () => inTransaction.value,
  },
);
const { alive } = useAliveGuard();

// A dropped stream takes its pinned database connection with it: the pending
// request gets no answer and an open transaction is rolled back by the server.
watch(status, (next) => {
  if (next === "open" || (!pending.value && !inTransaction.value)) return;
  const lostTransaction = inTransaction.value;
  const lostPrepared = transactionPrepared.value;
  stopRunning();
  setInTransaction(false);
  failure.value = {
    message: lostPrepared
      ? "The connection to the database was lost; the prepared transaction stays on the server until it is committed or rolled back."
      : lostTransaction
        ? "The connection to the database was lost; the open transaction was rolled back."
        : "The connection to the database was lost before the query finished.",
  };
  activeTab.value = "error";
});

async function onReconnect(): Promise<void> {
  reconnecting.value = true;
  try {
    await reconnect();
  } finally {
    reconnecting.value = false;
  }
}

function currentSelection(): { from: number; to: number } | null {
  return editor && codeMirror ? codeMirror.editorSelection(editor) : null;
}

function dispatch(req: RunRequest, mode: RunMode, confirm: boolean): void {
  const requestId = newRequestId();
  pending.value = { ...req, requestId, mode, text: query.value };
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
  if (!send(JSON.stringify(payload))) {
    stopRunning();
    failure.value = {
      message: "The query stream is not ready. Reconnect and try again.",
    };
    activeTab.value = "error";
  }
}

function run(mode: RunMode = "run"): void {
  if (running.value) return;
  if (status.value !== "open") {
    failure.value = { message: "The query stream is not connected yet." };
    activeTab.value = "error";
    return;
  }
  syncQueryFromEditor();
  if (!query.value.trim()) return;
  baselineQuery.value = query.value;
  const req = buildRunRequest(
    query.value,
    currentSelection(),
    mode,
    runAtCursor.value,
  );
  if (!req.query.trim()) return;
  codeMirror?.setEditorMarks(editor, []);
  dispatch(req, mode, false);
}

function confirmExecution(): void {
  pendingConfirmation.value = false;
  if (!lastRequest || status.value !== "open") return;
  dispatch(lastRequest, lastRequest.mode, true);
}

// The server answers a cancelled request with its own error frame, which is
// what ends the running state.
async function cancel(): Promise<void> {
  const routeId = queryConfig.value?.cancelRouteId;
  const requestId = pending.value?.requestId;
  if (!routeId || !requestId) return;
  cancelling.value = true;
  try {
    await runAction(
      props.connectionId,
      routeId,
      ctx,
      { requestId },
      queryConfig.value?.cancelParams ?? props.source?.params ?? {},
      "POST",
    );
  } catch (e) {
    cancelling.value = false;
    failure.value = { message: (e as Error).message };
  }
}

async function formatEditor(): Promise<void> {
  syncQueryFromEditor();
  const sel = currentSelection();
  const ranged = sel && sel.to > sel.from;
  const text = ranged ? query.value.slice(sel.from, sel.to) : query.value;
  try {
    const formatted = await formatQuery(text, editorLanguage.value);
    if (formatted === text) return;
    if (editor && codeMirror) {
      const from = ranged ? sel.from : 0;
      const to = ranged ? sel.to : editor.view.state.doc.length;
      editor.view.dispatch({
        changes: { from, to, insert: formatted },
        selection: { anchor: from, head: from + formatted.length },
      });
      syncQueryFromEditor();
    } else {
      query.value = formatted;
    }
  } catch (e) {
    notify.warn("Could not format the query", (e as Error).message);
  }
}

function locateError(): void {
  if (!errorLocation.value) return;
  codeMirror?.focusEditorAt(editor, errorLocation.value.from);
}

function openHistory(): void {
  historyOpen.value = true;
}

function useQueryText(text: string): void {
  void confirmBeforeDiscard(() => applyQuery(text)).then(() =>
    editor?.view.focus(),
  );
}

function openSave(text?: string): void {
  syncQueryFromEditor();
  saveText.value = text ?? query.value;
  if (!saveText.value.trim()) {
    notify.info("Nothing to save", "Write a query first.");
    return;
  }
  saveOpen.value = true;
}

function suggestName(text: string): string {
  return text.trim().split("\n")[0].slice(0, 60);
}

async function saveQuery(name: string): Promise<void> {
  try {
    await history.save(name, saveText.value);
    saveOpen.value = false;
    notify.success("Query saved", name);
  } catch (e) {
    saveDialog.value?.fail((e as Error).message);
  }
}

async function overwriteSaved(item: SavedQuery): Promise<void> {
  syncQueryFromEditor();
  try {
    await history.overwrite(item, query.value);
    notify.success("Saved query updated", item.name);
  } catch (e) {
    notify.error("Could not update the saved query", (e as Error).message);
  }
}

async function guarded(
  action: () => Promise<void>,
  failMessage: string,
): Promise<void> {
  try {
    await action();
  } catch (e) {
    notify.error(failMessage, (e as Error).message);
  }
}

function removeHistory(item: QueryHistoryItem): void {
  void guarded(() => history.remove(item), "Could not remove the query");
}

function clearHistory(): void {
  void guarded(() => history.clear(), "Could not clear the history");
}

function unsave(item: SavedQuery): void {
  void guarded(() => history.unsave(item), "Could not delete the saved query");
}

async function selectContext(param: string, value: string): Promise<void> {
  if (inTransaction.value || context.values[param] === value) return;
  await context.select(param, value);
  liveSource.params = {
    ...(props.source?.params ?? {}),
    ...context.params.value,
  };
  results.value = [];
  plan.value = null;
  failure.value = null;
  codeMirror?.setEditorMarks(editor, []);
  await onReconnect();
  void refreshCompletions();
}

async function loadCompletions(): Promise<CodeMirrorCompletion[]> {
  const routeId = queryConfig.value?.completionRouteId;
  if (!routeId) return [];
  const base =
    queryConfig.value?.completionParams ?? props.source?.params ?? {};
  const params = { ...base };
  for (const key of Object.keys(context.params.value)) {
    if (key in params || key === "database")
      params[key] = context.params.value[key];
  }
  try {
    const items = await fetchDoc<CodeMirrorCompletion[]>(
      props.connectionId,
      { routeId, params },
      ctx,
    );
    return Array.isArray(items) ? items : [];
  } catch {
    return [];
  }
}

async function refreshCompletions(): Promise<void> {
  const request = ++completionRequest;
  const items = await loadCompletions();
  if (request !== completionRequest || !alive()) return;
  completionItems.value = items;
  codeMirror?.setEditorCompletions(editor, items, editorLanguage.value);
}

function applyQuery(text: string): void {
  query.value = text;
  baselineQuery.value = text;
  codeMirror?.setEditorValue(editor, text);
}

const editorKeys = [
  { key: QUERY_KEYS.run, run: () => (run("run"), true) },
  { key: QUERY_KEYS.runAll, run: () => (run("all"), true) },
  {
    key: QUERY_KEYS.explain,
    run: () => {
      if (canExplain.value) run("explain");
      return canExplain.value;
    },
  },
  {
    key: QUERY_KEYS.format,
    run: () => {
      if (formattable.value) void formatEditor();
      return formattable.value;
    },
  },
  { key: QUERY_KEYS.history, run: () => (openHistory(), true) },
];

// The same shortcuts work with focus on the toolbar or the results.
function onPanelKeydown(event: KeyboardEvent): void {
  if (event.defaultPrevented) return;
  const mod = event.ctrlKey || event.metaKey;
  if (mod && event.key === "Enter") {
    event.preventDefault();
    run(event.shiftKey ? "all" : "run");
  } else if (mod && !event.shiftKey && event.key.toLowerCase() === "h") {
    event.preventDefault();
    openHistory();
  }
}

onMounted(async () => {
  void context.load();
  await nextTick();
  if (!alive()) return;
  if (!container.value) {
    useFallback.value = true;
    editorLoading.value = false;
    return;
  }
  editorLoading.value = true;
  try {
    const helpers = await import("@/codemirror");
    if (!alive() || !container.value) return;
    codeMirror = helpers;
    editor = helpers.createCodeMirrorEditor(container.value, {
      value: query.value,
      language: editorLanguage.value,
      ariaLabel: `${editorLabel.value} editor`,
      completions: completionItems.value,
      keys: editorKeys,
      onChange(value) {
        query.value = value;
      },
      onSelectionChange() {
        const sel = helpers.editorSelection(editor);
        hasSelection.value = sel.to > sel.from;
      },
    });
    editor.view.requestMeasure();
  } catch {
    if (alive()) useFallback.value = true;
  } finally {
    if (alive()) editorLoading.value = false;
  }
  if (alive() && !useFallback.value) void refreshCompletions();
});

watch(isDark, () => {
  codeMirror?.syncCodeMirrorTheme(editor);
});

watch(
  () =>
    JSON.stringify({
      connectionId: props.connectionId,
      routeId: props.source?.routeId,
      params: props.source?.params,
      resource: props.resource?.uid,
      initialQuery: queryConfig.value?.initialQuery,
      language: queryConfig.value?.language,
      completionRouteId: queryConfig.value?.completionRouteId,
      completionParams: queryConfig.value?.completionParams,
    }),
  async () => {
    await confirmBeforeDiscard(async () => {
      applyQuery(initialQuery());
      codeMirror?.setEditorLanguage(editor, editorLanguage.value);
      results.value = [];
      plan.value = null;
      stopRunning();
      failure.value = null;
      pendingConfirmation.value = false;
      confirmationMessage.value = "";
      await refreshCompletions();
    });
  },
);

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
  completionRequest += 1;
  try {
    editor?.view.destroy();
  } catch {
    /* already disposed */
  }
  editor = null;
});
</script>

<template>
  <div
    class="flex h-full flex-col"
    data-test="query-panel"
    @keydown="onPanelKeydown"
  >
    <StreamStatusBar
      :status="status"
      :error="streamError"
      :reconnecting="reconnecting"
      can-reconnect
      @reconnect="onReconnect"
    />
    <QueryToolbar
      :controls="controls"
      :values="context.values"
      :options="context.options.value"
      :loading="context.loading.value"
      :context-locked="inTransaction || running"
      :execute-label="executeLabel"
      :cancel-label="cancelLabel"
      :running="running"
      :cancelling="cancelling"
      :can-cancel="canCancel"
      :can-run="!running && status === 'open'"
      :run-at-cursor="runAtCursor"
      :has-selection="hasSelection"
      :can-explain="canExplain"
      :can-format="formattable"
      :in-transaction="inTransaction"
      @select="selectContext"
      @run="run('run')"
      @run-all="run('all')"
      @explain="(analyze) => run(analyze ? 'analyze' : 'explain')"
      @format="formatEditor"
      @cancel="cancel"
      @history="openHistory"
      @save="openSave()"
    />

    <div
      data-test="query-editor-pane"
      class="max-h-[70%] shrink-0 overflow-hidden"
      :style="{ height: `${editorHeight}px` }"
    >
      <SkeletonList v-if="editorLoading" :rows="3" />
      <textarea
        v-else-if="useFallback"
        v-model="query"
        :aria-label="`${editorLabel} editor`"
        class="h-full w-full resize-none bg-surface-0 p-3 font-mono text-xs outline-none dark:bg-surface-950"
      />
      <div
        v-show="!editorLoading && !useFallback"
        ref="container"
        class="shellcn-codemirror-host h-full"
      />
    </div>

    <div
      data-test="query-editor-resizer"
      role="separator"
      aria-orientation="horizontal"
      aria-label="Resize query editor"
      title="Drag to resize the editor (double-click to reset)"
      tabindex="0"
      :aria-valuemin="MIN_EDITOR_HEIGHT"
      :aria-valuemax="MAX_EDITOR_HEIGHT"
      :aria-valuenow="editorHeight"
      class="group relative h-2.5 shrink-0 cursor-row-resize touch-none border-y border-surface-200 bg-surface-50 transition-colors hover:bg-primary-500/10 focus-visible:bg-primary-500/15 focus-visible:outline-none dark:border-surface-800 dark:bg-surface-900"
      :class="{
        'bg-primary-500/10 dark:bg-primary-500/10': editorResize.resizing.value,
      }"
      @pointerdown="editorResize.start"
      @dblclick="editorResize.reset"
      @keydown="editorResize.onKeydown"
    >
      <span
        class="pointer-events-none absolute top-1/2 left-1/2 h-0.5 w-8 -translate-x-1/2 -translate-y-1/2 rounded-full bg-surface-300 transition-colors group-hover:bg-primary-500/70 group-focus-visible:bg-primary-500/70 dark:bg-surface-700"
        :class="{
          'bg-primary-500/80 dark:bg-primary-500/80':
            editorResize.resizing.value,
        }"
      />
    </div>

    <p
      v-if="running && drainStatus"
      role="status"
      aria-live="polite"
      data-test="query-draining"
      class="shrink-0 border-b border-surface-200 px-3 py-1 text-xs text-surface-500 dark:border-surface-800"
    >
      {{ drainStatus }}
    </p>

    <QueryResultsArea
      v-model:active="activeTab"
      :results="results"
      :failure="failure"
      :plan="plan"
      :running="running"
      :running-for="runningFor"
      :exportable="canExport"
      :label="`${editorLabel} results`"
      :empty-text="emptyText"
      @locate="locateError"
      @export="runExport"
    >
      <template #empty-hint>
        <p class="text-xs text-surface-400">
          <kbd class="font-sans">{{ shortcutLabel("run") }}</kbd>
          {{
            runAtCursor ? "runs the statement at the cursor" : "runs the query"
          }}
          ·
          <kbd class="font-sans">{{ shortcutLabel("runAll") }}</kbd>
          runs everything
        </p>
      </template>
    </QueryResultsArea>

    <QueryHistoryDrawer
      v-model:visible="historyOpen"
      v-model:search="history.search.value"
      v-model:only-here="history.onlyHere.value"
      :history="history.history.value"
      :saved="history.saved.value"
      :has-more="history.hasMore.value"
      :loading="history.loading.value"
      :error="history.error.value"
      :scope-label="scopeLabel"
      @use="useQueryText"
      @remove="removeHistory"
      @clear="clearHistory"
      @load-more="history.loadMore"
      @save-history="(item) => openSave(item.query)"
      @overwrite="overwriteSaved"
      @unsave="unsave"
      @retry="history.refresh"
    />

    <QuerySaveDialog
      ref="saveDialog"
      v-model:visible="saveOpen"
      :query="saveText"
      :suggestion="suggestName(saveText)"
      @save="saveQuery"
    />

    <Dialog
      :visible="pendingConfirmation"
      modal
      header="Confirm execution"
      @update:visible="(v) => !v && (pendingConfirmation = false)"
    >
      <p class="mb-4 text-sm text-surface-500" role="alert">
        {{ confirmationMessage }}
      </p>
      <div class="flex justify-end gap-2">
        <Button
          type="button"
          severity="secondary"
          @click="pendingConfirmation = false"
        >
          Cancel
        </Button>
        <Button type="button" severity="danger" @click="confirmExecution">
          {{ executeLabel }}
        </Button>
      </div>
    </Dialog>
  </div>
</template>
