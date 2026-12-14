<script setup lang="ts">
import IconSelectButton from "@/panels/shared/IconSelectButton.vue";
import { computed, ref, useTemplateRef } from "vue";
import Button from "primevue/button";
import Menu from "primevue/menu";
import Message from "primevue/message";
import { useLocalStorage } from "@vueuse/core";
import Tab from "primevue/tab";
import TabList from "primevue/tablist";
import Tabs from "primevue/tabs";
import AppIcon from "@/components/AppIcon.vue";
import QueryErrorPane from "./QueryErrorPane.vue";
import QueryPlanView from "./QueryPlanView.vue";
import QueryResultGrid from "./QueryResultGrid.vue";
import QueryResultJson from "./QueryResultJson.vue";
import { toTSV } from "./resultCells";
import { useNotify } from "@/composables/useNotify";
import {
  elapsedLabel,
  resultSummary,
  type QueryPlan,
  type StatementResult,
} from "./queryResults";

export interface QueryFailure {
  message: string;
  statementNumber?: number;
  statement?: string;
  located?: boolean;
}

const props = defineProps<{
  results: StatementResult[];
  failure: QueryFailure | null;
  plan: QueryPlan | null;
  running: boolean;
  runningFor: string;
  exportable: boolean;
  label: string;
  emptyText: string;
}>();

const active = defineModel<string>("active", { required: true });

const emit = defineEmits<{
  locate: [];
  export: [result: StatementResult, format: "csv" | "json"];
  "fetch-more": [cursor: string];
}>();

interface Entry {
  key: string;
  kind: "result" | "error" | "plan";
  title: string;
  result?: StatementResult;
}

const entries = computed<Entry[]>(() => {
  const list: Entry[] = props.results.map((r, i) => ({
    key: `r${i}`,
    kind: "result",
    title: `${i + 1} · ${resultSummary(r)}${r.elapsedMs != null ? ` · ${elapsedLabel(r.elapsedMs)}` : ""}`,
    result: r,
  }));
  if (props.plan) list.push({ key: "plan", kind: "plan", title: "Plan" });
  if (props.failure) list.push({ key: "error", kind: "error", title: "Error" });
  return list;
});

const current = computed(
  () =>
    entries.value.find((e) => e.key === active.value) ??
    entries.value.at(-1) ??
    null,
);

const notify = useNotify();

type ResultView = "grid" | "json";
const view = useLocalStorage<ResultView>("shellcn.query.resultView", "grid");
const viewOptions = [
  { value: "grid", label: "Grid view", icon: "table-2" },
  { value: "json", label: "JSON view", icon: "braces" },
];

async function copyResult(result: StatementResult): Promise<void> {
  try {
    await navigator.clipboard.writeText(toTSV(result.columns, result.rows));
    notify.success(
      "Copied",
      `${result.rows.length.toLocaleString()} rows as tab-separated text`,
    );
  } catch {
    notify.error("Could not copy", "The browser blocked clipboard access.");
  }
}

const exportMenu = ref<{ toggle: (event: Event) => void } | null>(null);
const exportItems = computed(() => [
  {
    label: "Export CSV",
    command: () =>
      current.value?.result && emit("export", current.value.result, "csv"),
  },
  {
    label: "Export JSON",
    command: () =>
      current.value?.result && emit("export", current.value.result, "json"),
  },
]);

const root = useTemplateRef<HTMLElement>("root");
defineExpose({ focus: () => root.value?.focus() });
</script>

<template>
  <div
    ref="root"
    role="region"
    :aria-label="label"
    tabindex="-1"
    data-focus-inset
    class="flex min-h-0 flex-1 flex-col overflow-hidden"
  >
    <Tabs
      v-if="entries.length > 1"
      :value="current?.key ?? ''"
      scrollable
      class="shrink-0"
      @update:value="active = String($event)"
    >
      <TabList>
        <Tab
          v-for="e in entries"
          :key="e.key"
          :value="e.key"
          :title="e.result?.statement ?? e.title"
          :data-test="
            e.kind === 'result' ? 'query-statement-tab' : `query-${e.kind}-tab`
          "
        >
          <span
            class="flex items-center gap-1 text-xs"
            :class="{ 'text-red-600 dark:text-red-400': e.kind === 'error' }"
          >
            <AppIcon
              v-if="e.kind !== 'result'"
              :icon="{
                type: 'lucide',
                value: e.kind === 'error' ? 'circle-x' : 'git-fork',
              }"
              :size="12"
            />
            {{ e.title }}
          </span>
        </Tab>
      </TabList>
    </Tabs>

    <Message
      v-if="current?.kind === 'result' && current.result?.warning"
      severity="warn"
      size="small"
      class="m-2 shrink-0"
      data-test="query-result-warning"
      >{{ current.result.warning }}</Message
    >
    <div
      v-if="
        current?.kind === 'result' &&
        current.result &&
        current.result.columns.length > 0
      "
      data-test="query-result-toolbar"
      class="flex shrink-0 items-center gap-2 border-b border-surface-200 px-3 py-1.5 text-xs text-muted-color dark:border-surface-800"
    >
      <span data-test="query-result-summary">
        {{ resultSummary(current.result) }}
        <span v-if="current.result.elapsedMs != null">
          · {{ elapsedLabel(current.result.elapsedMs) }}</span
        >
      </span>
      <IconSelectButton
        v-if="current.result.rows.length"
        v-model="view"
        :options="viewOptions"
        size="small"
        class="ml-auto"
        aria-label="Result view"
        data-test="query-result-view"
      />
      <Button
        v-if="current.result.rows.length"
        type="button"
        text
        size="small"
        severity="secondary"
        title="Copy the result as tab-separated text"
        data-test="query-copy-button"
        @click="copyResult(current.result)"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: 'clipboard-copy' }"
          :size="14"
        />
        Copy
      </Button>
      <template v-if="exportable && current.result.rows.length">
        <Button
          type="button"
          text
          size="small"
          severity="secondary"
          title="Export results"
          aria-haspopup="true"
          data-test="query-export-button"
          @click="exportMenu?.toggle($event)"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'download' }" :size="14" />
          Export
        </Button>
        <Menu ref="exportMenu" :model="exportItems" popup />
      </template>
    </div>

    <p
      v-if="failure && current?.kind === 'result'"
      role="alert"
      data-test="query-error-banner"
      class="flex shrink-0 items-start gap-2 border-b border-red-200 bg-red-50 px-3 py-1.5 text-xs break-words text-red-800 dark:border-red-900/60 dark:bg-red-950/40 dark:text-red-200"
    >
      <AppIcon
        :icon="{ type: 'lucide', value: 'circle-x' }"
        :size="14"
        class="mt-0.5 shrink-0"
      />
      <span class="min-w-0 flex-1">{{ failure.message }}</span>
    </p>
    <QueryErrorPane
      v-if="current?.kind === 'error' && failure"
      :message="failure.message"
      :statement="failure.statement"
      :statement-number="failure.statementNumber"
      :located="failure.located"
      @locate="emit('locate')"
    />
    <QueryPlanView
      v-else-if="current?.kind === 'plan' && plan"
      :key="plan.raw"
      :plan="plan"
    />
    <QueryResultJson
      v-else-if="
        current?.kind === 'result' &&
        current.result &&
        view === 'json' &&
        current.result.rows.length
      "
      :key="`json-${current.key}`"
      :result="current.result"
      :label="label"
    />
    <p
      v-else-if="
        current?.kind === 'result' &&
        current.result &&
        current.result.columns.length === 0
      "
      role="status"
      data-test="query-result-done"
      class="flex items-center gap-1.5 px-3 py-2 text-xs text-muted-color"
    >
      <AppIcon
        :icon="{ type: 'lucide', value: 'check' }"
        :size="14"
        class="shrink-0 text-green-700 dark:text-green-400"
      />
      <span data-test="query-result-summary">
        {{ resultSummary(current.result) }}
        <span v-if="current.result.elapsedMs != null">
          · {{ elapsedLabel(current.result.elapsedMs) }}</span
        >
      </span>
    </p>
    <QueryResultGrid
      v-else-if="current?.kind === 'result' && current.result"
      :key="current.key"
      :result="current.result"
      :label="label"
      :fetching="running"
      @fetch-more="emit('fetch-more', $event)"
    />
    <div
      v-else-if="running"
      role="status"
      aria-live="polite"
      data-test="query-running"
      class="flex flex-1 flex-col gap-2 p-4"
    >
      <span class="text-xs text-muted-color">Running… {{ runningFor }}</span>
      <div
        v-for="i in 4"
        :key="i"
        class="h-3 animate-pulse rounded bg-surface-100 motion-reduce:animate-none dark:bg-surface-800"
        :style="{ width: `${90 - i * 12}%` }"
      />
    </div>
    <div
      v-else
      class="flex flex-1 flex-col items-center justify-center gap-1 p-6 text-center"
      data-test="query-empty"
    >
      <p class="text-sm text-muted-color">{{ emptyText }}</p>
      <slot name="empty-hint" />
    </div>
  </div>
</template>
