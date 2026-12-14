<script setup lang="ts">
import { computed, inject, ref, watch } from "vue";
import { useLocalStorage } from "@vueuse/core";
import Button from "primevue/button";
import Message from "primevue/message";
import ProgressBar from "primevue/progressbar";
import { runAction } from "@/api/dataSource";
import { useStream } from "@/composables/useStream";
import { useConfirmAction } from "@/composables/useConfirmAction";
import { useNotify } from "@/composables/useNotify";
import type { PanelProps } from "../core/types";
import { closeScopeKey } from "../core/closeGuard";
import { scopeDockItem } from "@/stores/closeGuards";
import { useDockStore } from "@/stores/dock";
import type { TaskProgressPanelConfig } from "@/types/projection";
import StreamStatusBar from "./StreamStatusBar.vue";
import AppIcon from "@/components/AppIcon.vue";
import PanelLoader from "@/components/PanelLoader.vue";
import { useLogBuffer } from "./useLogBuffer";
import LogViewport from "./logview/LogViewport.vue";
import {
  framePercent,
  isTerminal,
  parseTaskFrame,
  phaseLabel,
  phaseOf,
  type TaskPhase,
} from "./taskState";

const props = defineProps<PanelProps>();

const MAX_LINES = 5000;

const cfg = computed(
  () => (props.config as TaskProgressPanelConfig | undefined) ?? {},
);
const notify = useNotify();
const { confirmDanger } = useConfirmAction();
const {
  lines,
  append: appendLines,
  clear: clearLines,
} = useLogBuffer(MAX_LINES);
const wrap = useLocalStorage("shellcn.logs.wrap", false);
const following = ref(true);
const statusText = ref<string | null>(null);
const phase = ref<TaskPhase>("running");
const failure = ref<string | null>(null);
const percent = ref<number | null>(null);
const busy = ref<"retry" | "cancel" | null>(null);
const reconnecting = ref(false);

// The dock learns a task failed, so an action that fixes the cause can
// dismiss it.
const scope = inject(closeScopeKey, null);
watch(phase, (p) => {
  const item = scopeDockItem(scope?.() ?? "");
  if (item)
    useDockStore().markFailed(item.connectionId, item.itemId, p === "failed");
});

function onFrame(frame: string): void {
  const parsed = parseTaskFrame(frame);
  if (!parsed) {
    appendLines(frame);
    return;
  }
  if (parsed.status) {
    statusText.value = parsed.status;
    phase.value = phaseOf(parsed.status);
  }
  if (parsed.error) {
    failure.value = parsed.error;
    if (!parsed.status) phase.value = "failed";
  }
  const pct = framePercent(parsed);
  if (pct !== null) percent.value = pct;
  const line = parsed.line ?? parsed.message ?? parsed.error;
  if (line) appendLines(line);
}

const { status, error, reconnect } = useStream(
  props.connectionId,
  props.source,
  { resource: props.resource, record: props.record },
  onFrame,
);

const sawOpen = ref(false);
watch(
  status,
  (next) => {
    if (next === "open") sawOpen.value = true;
    if (next === "closed" && sawOpen.value && phase.value === "running") {
      phase.value = "ended";
    }
  },
  { immediate: true },
);

watch(phase, (next, prev) => {
  if (prev !== "running" || !isTerminal(next)) return;
  const title = cfg.value.title || "Task";
  if (next === "succeeded") notify.success(`${title} completed`);
  else if (next === "failed")
    notify.error(`${title} failed`, failure.value ?? undefined);
  else if (next === "cancelled") notify.info(`${title} cancelled`);
});

const terminal = computed(() => isTerminal(phase.value));
// A task that reported its outcome closes its stream on purpose; only a stream
// that ended without one is worth a connection status and a reconnect.
const finished = computed(() => terminal.value && phase.value !== "ended");
const shownPercent = computed(() =>
  phase.value === "succeeded" ? 100 : percent.value,
);
const progressMode = computed(() =>
  shownPercent.value == null && !terminal.value
    ? "indeterminate"
    : "determinate",
);
const label = computed(() =>
  phase.value === "running" && statusText.value
    ? statusText.value
    : phaseLabel[phase.value],
);
const canCancel = computed(
  () => Boolean(cfg.value.cancelRouteId) && !terminal.value,
);
const canRetry = computed(
  () =>
    Boolean(cfg.value.retryRouteId) &&
    (phase.value === "failed" ||
      phase.value === "cancelled" ||
      phase.value === "ended"),
);
const outcome = computed(() => {
  switch (phase.value) {
    case "succeeded":
      return { severity: "success", text: "Task completed." };
    case "failed":
      return { severity: "error", text: failure.value ?? "Task failed." };
    case "cancelled":
      return { severity: "warn", text: "Task was cancelled." };
    case "ended":
      return {
        severity: "secondary",
        text: "The task stream ended before reporting a final status.",
      };
    default:
      return null;
  }
});

async function run(
  kind: "retry" | "cancel",
  routeId: string,
): Promise<boolean> {
  busy.value = kind;
  try {
    await runAction(
      props.connectionId,
      routeId,
      { resource: props.resource, record: props.record },
      {},
      {},
      "POST",
    );
    return true;
  } catch (e) {
    notify.error(
      kind === "retry"
        ? "Could not retry the task"
        : "Could not cancel the task",
      (e as Error).message,
    );
    return false;
  } finally {
    busy.value = null;
  }
}

function cancel(): void {
  const routeId = cfg.value.cancelRouteId;
  if (!routeId) return;
  confirmDanger({
    header: "Cancel task",
    message: `Cancel ${cfg.value.title || "this task"}? Work in progress may be lost.`,
    acceptLabel: "Cancel task",
    accept: async () => {
      if (await run("cancel", routeId)) notify.info("Cancellation requested");
    },
  });
}

async function retry(): Promise<void> {
  const routeId = cfg.value.retryRouteId;
  if (!routeId || !(await run("retry", routeId))) return;
  notify.success("Task restarted");
  phase.value = "running";
  statusText.value = null;
  failure.value = null;
  percent.value = null;
  sawOpen.value = false;
  clearLines();
  following.value = true;
  await onReconnect();
}

async function onReconnect(): Promise<void> {
  reconnecting.value = true;
  try {
    await reconnect();
  } finally {
    reconnecting.value = false;
  }
}

const showInitialLoader = computed(
  () => !lines.value.length && status.value === "connecting",
);
const emptyText = computed(() =>
  status.value === "open" ? "No task output yet." : "No task output received.",
);
</script>

<template>
  <div class="flex h-full flex-col bg-surface-0 dark:bg-surface-950">
    <StreamStatusBar
      v-if="!finished"
      :status="status"
      :error="error"
      :reconnecting="reconnecting"
      can-reconnect
      @reconnect="onReconnect"
    />

    <div
      class="space-y-3 border-b border-surface-200 px-4 py-3 dark:border-surface-800"
    >
      <div class="flex items-center justify-between gap-3">
        <div class="min-w-0">
          <h2
            class="truncate text-sm font-semibold text-surface-900 dark:text-surface-0"
          >
            {{ cfg.title || "Task progress" }}
          </h2>
          <p
            class="text-xs text-muted-color"
            role="status"
            aria-live="polite"
            data-test="task-status"
          >
            {{ label }}
          </p>
        </div>
        <div class="flex shrink-0 items-center gap-2">
          <Button
            v-if="canRetry"
            type="button"
            size="small"
            severity="secondary"
            label="Retry"
            :loading="busy === 'retry'"
            :disabled="busy !== null"
            data-test="task-retry"
            @click="retry"
          >
            <template #icon>
              <AppIcon
                :icon="{ type: 'lucide', value: 'rotate-cw' }"
                :size="14"
              />
            </template>
          </Button>
          <Button
            v-if="canCancel"
            type="button"
            size="small"
            severity="danger"
            outlined
            label="Cancel"
            :loading="busy === 'cancel'"
            :disabled="busy !== null"
            data-test="task-cancel"
            @click="cancel"
          >
            <template #icon>
              <AppIcon :icon="{ type: 'lucide', value: 'square' }" :size="14" />
            </template>
          </Button>
          <Button
            type="button"
            size="small"
            text
            :severity="wrap ? 'primary' : 'secondary'"
            :aria-pressed="wrap"
            aria-label="Wrap lines"
            title="Wrap lines"
            @click="wrap = !wrap"
          >
            <template #icon>
              <AppIcon
                :icon="{ type: 'lucide', value: 'wrap-text' }"
                :size="15"
              />
            </template>
          </Button>
        </div>
      </div>
      <ProgressBar
        class="h-2"
        :mode="progressMode"
        :value="shownPercent ?? 0"
        :show-value="shownPercent != null"
        :aria-label="
          shownPercent == null
            ? 'Task in progress'
            : `Task progress ${Math.round(shownPercent)}%`
        "
      />
      <Message
        v-if="outcome"
        :severity="outcome.severity"
        :closable="false"
        data-test="task-outcome"
        >{{ outcome.text }}</Message
      >
    </div>

    <LogViewport
      v-model:following="following"
      :lines="lines"
      :wrap="wrap"
      :timestamps="true"
      :pattern="null"
      :new-lines="0"
    >
      <PanelLoader v-if="showInitialLoader" />
      <div v-else-if="!lines.length" class="px-3 text-muted-color">
        {{ emptyText }}
      </div>
    </LogViewport>
  </div>
</template>
