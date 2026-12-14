<script setup lang="ts">
import { panelSourceKey } from "@/panels/shared/panelSource";
import { rowRef } from "@/types/projection";
import {
  computed,
  onActivated,
  onDeactivated,
  onScopeDispose,
  ref,
  watch as vueWatch,
} from "vue";
import { useDocumentVisibility, useIntervalFn } from "@vueuse/core";
import Timeline from "primevue/timeline";
import Button from "primevue/button";
import { fetchPage, watch as watchResource } from "@/api/dataSource";
import type { PanelProps } from "../core/types";
import type { Row, TimelinePanelConfig } from "@/types/projection";
import PanelError from "../shared/PanelError.vue";
import WatchEndedBar from "../shared/WatchEndedBar.vue";
import { useReportWatchEnded } from "../core/watchEnded";
import SkeletonList from "@/components/SkeletonList.vue";
import AppIcon from "@/components/AppIcon.vue";
import { badgeClassFor } from "../shared/severity";
import { useRefreshableSource } from "../shared/useRefreshableSource";
import { useLiveCollection } from "../shared/useLiveCollection";

const props = defineProps<PanelProps>();

const cfg = computed(
  () => (props.config as TimelinePanelConfig | undefined) ?? {},
);
const active = ref(true);
const visibility = useDocumentVisibility();

const timestampField = computed(() => cfg.value.timestampField ?? "time");
const titleField = computed(() => cfg.value.titleField ?? "title");
const bodyField = computed(() => cfg.value.bodyField ?? "body");
const severityField = computed(() => cfg.value.severityField ?? "severity");
const iconField = computed(() => cfg.value.iconField ?? "icon");
const resourceField = computed(() => cfg.value.resourceField ?? "");
const emptyText = computed(() => cfg.value.emptyText ?? "No events.");
const refreshMs = computed(() => cfg.value.refreshIntervalMs ?? 0);
const hasWatch = computed(() => Boolean(cfg.value.watch));
const MAX_ROWS = 200;

async function loadTimeline(): Promise<Row[]> {
  if (!props.source) return [];
  const page = await fetchPage<Row>(
    props.connectionId,
    props.source,
    { resource: props.resource, record: props.record },
    { limit: 100 },
  );
  return page.items;
}

const {
  data: rows,
  refreshing,
  error,
  showInitialLoader,
  blockingError,
  load,
  reset,
} = useRefreshableSource<Row[]>(loadTimeline, {
  initialValue: () => [],
  connectionId: () => props.connectionId,
  active,
});

function text(row: Row, key: string): string {
  const value = row[key];
  if (value === undefined || value === null) return "";
  if (typeof value === "object") return JSON.stringify(value);
  return String(value);
}

function timeText(row: Row): string {
  const value = text(row, timestampField.value);
  if (!value) return "";
  const ts = Date.parse(value);
  return Number.isNaN(ts) ? value : new Date(ts).toLocaleString();
}

function resourceText(row: Row): string {
  if (!resourceField.value) return "";
  const value = row[resourceField.value];
  if (value && typeof value === "object") {
    const ref = value as {
      kind?: unknown;
      name?: unknown;
      namespace?: unknown;
    };
    const name = [ref.namespace, ref.name].filter(Boolean).join("/");
    return (
      [ref.kind, name].filter(Boolean).join(" ") ||
      text(row, resourceField.value)
    );
  }
  return text(row, resourceField.value);
}

// A server id when there is one; otherwise every displayed field, so two
// events in the same second with different bodies or objects stay distinct.
function rowKey(row: Row): string {
  const ref = rowRef(row);
  const id = ref?.uid ?? row.uid ?? row.id;
  if (typeof id === "string" || typeof id === "number") return String(id);
  return [
    timestampField.value,
    titleField.value,
    severityField.value,
    bodyField.value,
    resourceField.value,
  ]
    .map((field) => (field ? text(row, field) : ""))
    .join("|");
}

const { apply: mergeEvent } = useLiveCollection({
  rows,
  keyOf: rowKey,
  prepend: true,
  max: MAX_ROWS,
});

let stopWatch: (() => void) | null = null;
const watchEnded = ref<string | null>(null);
useReportWatchEnded(() => watchEnded.value);
function startWatch(): void {
  const source = cfg.value.watch;
  if (stopWatch || !source) return;
  watchEnded.value = null;
  stopWatch = watchResource(
    props.connectionId,
    source,
    { resource: props.resource, record: props.record },
    mergeEvent,
    {
      onResync: () => void load(),
      onEnded: (reason) => (watchEnded.value = reason),
    },
  );
}
function reconnectWatch(): void {
  stopWatching();
  void load();
  startWatch();
}
function stopWatching(): void {
  stopWatch?.();
  stopWatch = null;
}
onScopeDispose(stopWatching);

const { pause, resume } = useIntervalFn(load, () => refreshMs.value || 1000, {
  immediate: false,
});

onActivated(() => {
  active.value = true;
});

onDeactivated(() => {
  active.value = false;
});

vueWatch(
  () => [...panelSourceKey(props), JSON.stringify(cfg.value.watch ?? null)],
  () => {
    reset();
    void load();
    // A live watch is bound to the params it was opened with.
    if (stopWatch) {
      stopWatching();
      startWatch();
    }
  },
  { immediate: true },
);

vueWatch(
  () =>
    refreshMs.value > 0 &&
    !hasWatch.value &&
    active.value &&
    visibility.value === "visible",
  (on) => {
    if (!on) {
      pause();
      return;
    }
    resume();
  },
  { immediate: true },
);

vueWatch(
  () => hasWatch.value && active.value,
  (on) => (on ? startWatch() : stopWatching()),
  { immediate: true },
);
</script>

<template>
  <div class="flex h-full flex-col">
    <WatchEndedBar :reason="watchEnded" @reconnect="reconnectWatch" />
    <div
      class="flex items-center justify-end border-b border-surface-200 px-3 py-2 dark:border-surface-800"
    >
      <Button
        type="button"
        severity="secondary"
        :disabled="refreshing"
        @click="load"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: 'refresh-cw' }"
          :size="14"
          :loading="refreshing"
        />
        Refresh
      </Button>
    </div>

    <div class="min-h-0 flex-1 overflow-auto p-4">
      <SkeletonList v-if="showInitialLoader" />
      <PanelError
        v-else-if="blockingError"
        :message="blockingError"
        retryable
        @retry="load"
      />
      <template v-else>
        <PanelError
          v-if="error"
          class="mb-4"
          :message="error"
          retryable
          @retry="load"
        />
        <div v-if="!rows.length" class="text-sm text-muted-color">
          {{ emptyText }}
        </div>
        <Timeline v-else :value="rows">
          <template #opposite="{ item }">
            {{ timeText(item as Row) }}
          </template>
          <template #marker="{ item }">
            <AppIcon
              :icon="{
                type: 'lucide',
                value: text(item as Row, iconField) || 'circle',
              }"
              :size="13"
            />
          </template>
          <template #content="{ item }">
            <article class="min-w-0">
              <div class="flex min-w-0 items-center gap-2">
                <h3
                  class="min-w-0 truncate text-sm font-medium text-surface-900 dark:text-surface-0"
                >
                  {{ text(item as Row, titleField) || "Event" }}
                </h3>
                <span
                  v-if="text(item as Row, severityField)"
                  class="shrink-0 rounded-full px-2 py-0.5 text-xs"
                  :class="
                    badgeClassFor(undefined, text(item as Row, severityField))
                  "
                  >{{ text(item as Row, severityField) }}</span
                >
              </div>
              <p
                v-if="resourceText(item as Row)"
                class="mt-0.5 truncate font-mono text-xs text-muted-color"
                data-test="timeline-resource"
              >
                {{ resourceText(item as Row) }}
              </p>
              <p
                v-if="text(item as Row, bodyField)"
                class="mt-1 text-sm leading-relaxed wrap-break-word whitespace-pre-wrap text-surface-600 dark:text-surface-300"
              >
                {{ text(item as Row, bodyField) }}
              </p>
            </article>
          </template>
        </Timeline>
      </template>
    </div>
  </div>
</template>
