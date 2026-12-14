<script setup lang="ts">
import Button from "primevue/button";
import {
  computed,
  nextTick,
  onMounted,
  reactive,
  ref,
  useTemplateRef,
  watch,
} from "vue";
import { fetchDoc, interpolate, resolveParams } from "@/api/dataSource";
import { exportMatrix } from "../shared/exportData";
import type { DataSource, QueryEditorConfig } from "@/types/projection";
import type { PanelProps } from "../core/types";
import SkeletonList from "@/components/SkeletonList.vue";
import StreamStatusBar from "./StreamStatusBar.vue";
import {
  COMPLETION_RELATION_PARAM,
  EMPTY_CATALOG,
  type CompletionCatalog,
} from "@/types/completion";
import {
  cachedCatalog,
  catalogKey,
  type CatalogBucket,
  changesSchema,
  forgetCatalogs,
} from "../query/completionCache";
import { useDirtyGuard } from "../shared/useDirtyGuard";
import { useNotify } from "@/composables/useNotify";
import { useAuthStore } from "@/stores/auth";
import QueryToolbar from "../query/QueryToolbar.vue";
import QueryResultsArea from "../query/QueryResultsArea.vue";
import QueryHistoryDrawer from "../query/QueryHistoryDrawer.vue";
import QuerySaveDialog from "../query/QuerySaveDialog.vue";
import QueryConfirmDialog from "../query/QueryConfirmDialog.vue";
import QueryEditorResizer from "../query/QueryEditorResizer.vue";
import { useQueryContext } from "../query/useQueryContext";
import { useQueryHistory } from "../query/useQueryHistory";
import { useEditorResize } from "../query/useEditorResize";
import { useQueryCodeEditor } from "../query/useQueryCodeEditor";
import { useQueryRun } from "../query/useQueryRun";
import { useQuerySaving } from "../query/useQuerySaving";
import { canFormat, formatQuery } from "../query/formatQuery";
import { QUERY_KEYS, shortcutLabel } from "../query/queryShortcuts";
import type { StatementResult } from "../query/queryResults";

const props = defineProps<PanelProps>();
const queryConfig = computed(
  () => props.config as QueryEditorConfig | undefined,
);
const ctx = { resource: props.resource, record: props.record };
const notify = useNotify();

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
const historyOpen = ref(false);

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

const editorKeys = [
  { key: QUERY_KEYS.run, run: () => (runner.run("run"), true) },
  { key: QUERY_KEYS.runAll, run: () => (runner.run("all"), true) },
  {
    key: QUERY_KEYS.explain,
    run: () => {
      if (canExplain.value) runner.run("explain");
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

const editor = useQueryCodeEditor({
  query,
  language: editorLanguage,
  ariaLabel: computed(() => `${editorLabel.value} editor`),
  keys: editorKeys,
  loadCompletions,
});
const { loading: editorLoading, fallback: useFallback, hasSelection } = editor;

const runner = useQueryRun({
  connectionId: props.connectionId,
  source: props.source ? liveSource : undefined,
  ctx,
  panelKey: props.panelKey,
  config: queryConfig,
  query,
  baselineQuery,
  editor,
  record: history.record,
});
const {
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
} = runner;

const resultsArea = useTemplateRef<{ focus: () => void }>("resultsArea");
const editorResize = useEditorResize("shellcn:query-editor:height");
const editorHeight = editorResize.height;
watch(editorHeight, async () => {
  await nextTick();
  editor.remeasure();
});

const { confirmBeforeDiscard } = useDirtyGuard({
  isDirty: () => {
    editor.flush();
    return query.value !== baselineQuery.value;
  },
  header: "Discard unsaved query changes?",
  message: "The current query has unsaved changes. Discard them and continue?",
});

const saving = useQuerySaving(history, () => {
  editor.sync();
  return query.value;
});
const { saveOpen, saveText } = saving;

function runExport(result: StatementResult, format: "csv" | "json"): void {
  exportMatrix(
    props.source?.routeId ?? "query",
    result.columns,
    result.rows,
    format,
  );
}

async function formatEditor(): Promise<void> {
  editor.sync();
  const sel = editor.selection();
  const range = sel && sel.to > sel.from ? sel : undefined;
  const text = range ? query.value.slice(range.from, range.to) : query.value;
  try {
    const formatted = await formatQuery(text, editorLanguage.value);
    if (formatted !== text) editor.replace(formatted, range);
  } catch (e) {
    notify.warn("Could not format the query", (e as Error).message);
  }
}

function openHistory(): void {
  historyOpen.value = true;
}

function applyQuery(text: string): void {
  editor.setValue(text);
  baselineQuery.value = text;
}

function useQueryText(text: string): void {
  void confirmBeforeDiscard(() => applyQuery(text)).then(() => editor.focus());
}

async function selectContext(param: string, value: string): Promise<void> {
  if (inTransaction.value || context.values[param] === value) return;
  await context.select(param, value);
  liveSource.params = {
    ...(props.source?.params ?? {}),
    ...context.params.value,
  };
  runner.clear();
  await runner.reconnect();
  void editor.refreshCompletions();
}

function completionParams(): Record<string, string> {
  const base =
    queryConfig.value?.completionParams ?? props.source?.params ?? {};
  try {
    return { ...resolveParams(base, ctx), ...context.params.value };
  } catch {
    return { ...context.params.value };
  }
}

const auth = useAuthStore();

function fetchCatalog(
  routeId: string,
  params: Record<string, string>,
  bucket: CatalogBucket = "catalog",
): Promise<CompletionCatalog> {
  return cachedCatalog(
    catalogKey(auth.user?.id ?? "", props.connectionId, routeId, params),
    () =>
      fetchDoc<CompletionCatalog>(props.connectionId, { routeId, params }, ctx),
    Date.now(),
    bucket,
  );
}

async function loadCompletions(): Promise<CompletionCatalog> {
  const routeId = queryConfig.value?.completionRouteId;
  if (!routeId) return EMPTY_CATALOG;
  const params = completionParams();
  try {
    const catalog = await fetchCatalog(routeId, params);
    if (!Array.isArray(catalog?.items)) return EMPTY_CATALOG;
    if (!catalog.columnsOnDemand) return catalog;
    return {
      ...catalog,
      loadColumns: (relation) =>
        fetchCatalog(
          routeId,
          { ...params, [COMPLETION_RELATION_PARAM]: relation },
          "relation",
        ),
    };
  } catch {
    return EMPTY_CATALOG;
  }
}

watch(results, (next) => {
  if (!changesSchema(next.map((r) => r.statement))) return;
  forgetCatalogs(props.connectionId);
  void editor.refreshCompletions();
});

// The same shortcuts work with focus on the toolbar or the results.
function onPanelKeydown(event: KeyboardEvent): void {
  if (event.defaultPrevented) return;
  const mod = event.ctrlKey || event.metaKey;
  if (mod && event.key === "Enter") {
    event.preventDefault();
    runner.run(event.shiftKey ? "all" : "run");
  } else if (mod && !event.shiftKey && event.key.toLowerCase() === "h") {
    event.preventDefault();
    openHistory();
  }
}

onMounted(() => void context.load());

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
      editor.setLanguage(editorLanguage.value);
      runner.reset();
      await editor.refreshCompletions();
    });
  },
);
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
      @reconnect="runner.reconnect"
    />
    <QueryToolbar
      v-model:manual-commit="manualCommit"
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
      :read-only="streamInfo?.readOnly === true"
      :transactions="streamInfo?.transactions === true"
      @select="selectContext"
      @commit="runner.endTransaction('commit')"
      @rollback="runner.endTransaction('rollback')"
      @run="runner.run('run')"
      @run-all="runner.run('all')"
      @explain="(analyze) => runner.run(analyze ? 'analyze' : 'explain')"
      @format="formatEditor"
      @cancel="runner.cancel"
      @history="openHistory"
      @save="saving.openSave()"
    />

    <div class="relative shrink-0">
      <!-- The editor takes Tab to indent, so keyboard users need a way past it. -->
      <Button
        size="small"
        severity="secondary"
        class="sr-only focus:not-sr-only focus:absolute focus:top-2 focus:right-3 focus:z-10 focus:px-2.5 focus:py-1.5 focus:shadow-md"
        data-test="skip-to-results"
        @click="resultsArea?.focus()"
      >
        Skip to results
      </Button>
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
          :ref="editor.container"
          class="shellcn-codemirror-host h-full"
        />
      </div>
    </div>

    <QueryEditorResizer :resize="editorResize" />

    <p
      v-if="running && drainStatus"
      role="status"
      aria-live="polite"
      data-test="query-draining"
      class="shrink-0 border-b border-surface-200 px-3 py-1 text-xs text-muted-color dark:border-surface-800"
    >
      {{ drainStatus }}
    </p>

    <QueryResultsArea
      ref="resultsArea"
      v-model:active="activeTab"
      :results="results"
      :failure="failure"
      :plan="plan"
      :running="running"
      :running-for="runningFor"
      :exportable="canExport"
      :label="`${editorLabel} results`"
      :empty-text="emptyText"
      @locate="runner.locateError"
      @fetch-more="runner.fetchMore"
      @export="runExport"
    >
      <template #empty-hint>
        <p class="text-xs text-muted-color">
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
      @remove="saving.removeHistory"
      @clear="saving.clearHistory"
      @load-more="
        history.loadMore((e) =>
          notify.error('Could not load more history', e.message),
        )
      "
      @save-history="(item) => saving.openSave(item.query)"
      @overwrite="saving.overwriteSaved"
      @unsave="saving.unsave"
      @retry="history.refresh"
    />

    <QuerySaveDialog
      :ref="saving.saveDialog"
      v-model:visible="saveOpen"
      :query="saveText"
      :suggestion="saving.suggestName(saveText)"
      @save="saving.saveQuery"
    />

    <QueryConfirmDialog
      v-model:visible="pendingConfirmation"
      :message="confirmationMessage"
      :execute-label="executeLabel"
      @confirm="runner.confirmExecution"
    />
  </div>
</template>
