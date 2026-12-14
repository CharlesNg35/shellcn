<script setup lang="ts">
import { computed, reactive, ref, watch } from "vue";
import { useLocalStorage } from "@vueuse/core";
import Button from "primevue/button";
import MultiSelect from "primevue/multiselect";
import Select from "primevue/select";
import { useStream } from "@/composables/useStream";
import { useNotify } from "@/composables/useNotify";
import PanelLoader from "@/components/PanelLoader.vue";
import type { DataSource, LogStreamConfig } from "@/types/projection";
import type { PanelProps } from "../core/types";
import StreamStatusBar from "./StreamStatusBar.vue";
import { useStreamControls } from "../shared/useStreamControls";
import { useLogBuffer } from "./useLogBuffer";
import { takeCursor } from "./logview/logCursor";
import { buildMatcher } from "./logview/logMatcher";
import type { LogLevel } from "./logview/logLevel";
import { useLogView } from "./logview/useLogView";
import { MAX_DROPS, useLogResume } from "./logview/useLogResume";
import { resumePoint } from "./logview/resumePoint";
import { createFrameIntake } from "./logview/frameIntake";
import type { LogLine } from "./logview/logLine";
import LogLineDialog from "./logview/LogLineDialog.vue";
import { logFileName, logFileText, saveText } from "./logview/logDownload";
import LogToolbar from "./logview/LogToolbar.vue";
import LogViewport from "./logview/LogViewport.vue";
import LogRangePicker from "./logview/LogRangePicker.vue";
import { sourceClass } from "./logview/logFormat";
import { writeClipboardText } from "./terminal/clipboardWrite";

const props = defineProps<PanelProps>();

const MAX_LINES = 100_000;
// Enough to cover a short gap without a long scan on resume.
const RESUME_TAIL = 10_000;
const REPLAY_FRAMES = 256;
// One budget for the tab: parsed lines plus the frames kept for re-attaching.
const LINE_BYTES = 64 * 1024 * 1024;
const REPLAY_BYTES = 8 * 1024 * 1024;

const notify = useNotify();
const following = ref(true);
const wrap = useLocalStorage("shellcn.logs.wrap", false);
const timestamps = useLocalStorage("shellcn.logs.timestamps", true);
const query = reactive({
  text: "",
  regex: false,
  caseSensitive: false,
  levels: [] as LogLevel[],
  sources: [] as string[],
});
// Sources seen in this stream (pods, containers, replicas), for the filter.
const MAX_SOURCES = 64;
const sources = ref<string[]>([]);
function noteSources(parsed: LogLine[]): void {
  for (const line of parsed) {
    const src = line.source;
    if (
      src &&
      sources.value.length < MAX_SOURCES &&
      !sources.value.includes(src)
    ) {
      sources.value = [...sources.value, src].sort();
    }
  }
}
const reconnecting = ref(false);

const cfg = computed(() => props.config as LogStreamConfig | undefined);
const controls = computed(() => cfg.value?.controls ?? []);
const previous = ref(false);
const {
  values: controlValues,
  options: controlOptions,
  load: loadControls,
  visible: controlVisible,
  applyTo: applyControls,
} = useStreamControls(props.connectionId, controls, {
  resource: props.resource,
  record: props.record,
});

// A reactive copy of the source: a control or range change rewrites its params
// and reconnects, so the stream re-parameterizes without remounting the panel.
const liveSource = reactive<DataSource>({
  routeId: props.source?.routeId ?? "",
  method: props.source?.method,
  params: { ...(props.source?.params ?? {}) },
});
const streamSource = props.source ? liveSource : undefined;
const since = ref(liveSource.params?.since || "all");
const tail = ref(liveSource.params?.tail ?? "");

const {
  lines,
  parse,
  push,
  snapshot,
  clear: clearBuffer,
} = useLogBuffer(MAX_LINES, { maxBytes: LINE_BYTES });
const sawTimestamp = ref(false);
const expanded = ref<LogLine | null>(null);

// Set while a resumed stream may replay lines the viewer already has.
const intake = createFrameIntake();
// Assigned once the stream status exists; frames can only arrive after that.
let markProgress = (): void => {};

// The source's own resume position, for a change feed that has one; sent back
// as `cursor` when the stream resumes.
let resumeCursor: string | undefined;

function onFrame(raw: string): void {
  const { frame, cursor } = takeCursor(raw);
  if (cursor) resumeCursor = cursor;
  if (!frame) return;
  const { lines: admitted, progressed } = intake.admit(parse(frame));
  noteSources(admitted);
  push(admitted);
  if (progressed) markProgress();
}

const { status, error, closeCode, failureStatus, reconnect } = useStream(
  props.connectionId,
  streamSource,
  { resource: props.resource, record: props.record },
  onFrame,
  { replayLimit: REPLAY_FRAMES, replayBytes: REPLAY_BYTES },
);

// A source that sends its backlog on every (re)open repeats lines unless it
// honors `since` and the view has a timestamped line to resume from; one
// without a backlog (a live feed) only ever sends new lines.
function canResume(): boolean {
  if (resumeCursor) return true;
  if (!cfg.value?.since && !cfg.value?.tail) return true;
  if (!cfg.value?.since) return false;
  // With nothing logged yet there is nothing to repeat: keep waiting.
  const shown = snapshot();
  return resumePoint(shown) !== null || shown.every((line) => line.system);
}

// Resumes from the last shown line's time; the boundary drops whatever the
// runtime replays at or before it, so the view neither repeats nor skips
// lines. The tail stays bounded because some runtimes (podman's k8s-file)
// scan the whole log for `since` alone, and nothing past the buffer would be
// kept anyway.
async function resume(): Promise<void> {
  if (!props.source) return;
  const boundary = cfg.value?.since ? resumePoint(snapshot()) : null;
  intake.resumeFrom(
    boundary,
    snapshot().some((line) => !line.system),
  );
  if (boundary) {
    liveSource.params = {
      ...liveSource.params,
      since: boundary.since,
      ...(cfg.value?.tail ? { tail: String(RESUME_TAIL) } : {}),
    };
  }
  if (resumeCursor)
    liveSource.params = { ...liveSource.params, cursor: resumeCursor };
  await onReconnect();
}

// Synchronous, so the boundary is current before the first replayed frame.
watch(
  status,
  (next) => {
    if (next === "open") intake.reopened(() => resumePoint(snapshot()));
  },
  { flush: "sync" },
);

const autoResume = useLogResume({
  status,
  closeCode,
  failureStatus,
  enabled: () => Boolean(props.source) && liveSource.params?.follow !== "false",
  canResume,
  resume,
});
markProgress = autoResume.progressed;
const resumePhase = autoResume.phase;
const resumeWaiting = computed(
  () => autoResume.waiting.value && resumePhase.value === "retrying",
);

// The source stopped rather than the path failing: say so plainly.
const settled = computed(() =>
  ["restarting", "ended", "exhausted"].includes(resumePhase.value),
);
const statusNote = computed(() => {
  switch (resumePhase.value) {
    case "restarting":
      return "Log ended — waiting for the source to restart";
    case "ended":
      return "Log ended";
    case "exhausted":
      return `Stopped after ${MAX_DROPS} attempts`;
    default:
      return undefined;
  }
});
// A resumed stream that only replays known lines opens briefly while the
// source is down; keep the ended state on screen instead of flickering.
const barStatus = computed(() =>
  settled.value && status.value === "open" ? "closed" : status.value,
);

function clearLines(): void {
  intake.reset();
  clearBuffer();
  sources.value = [];
  query.sources = [];
}

const matcher = computed(() =>
  buildMatcher({
    text: query.text,
    regex: query.regex,
    caseSensitive: query.caseSensitive,
    levels: query.levels,
    sources: query.sources,
  }),
);
const { visible, newLines } = useLogView(lines, matcher, following);
watch(lines, (all) => {
  if (
    !sawTimestamp.value &&
    all.length &&
    all[all.length - 1].ts !== undefined
  ) {
    sawTimestamp.value = true;
  }
});

async function manualReconnect(): Promise<void> {
  if (!canResume()) {
    restream();
    return;
  }
  autoResume.reset();
  await resume();
}

async function onReconnect(): Promise<void> {
  reconnecting.value = true;
  try {
    await reconnect();
  } finally {
    reconnecting.value = false;
  }
}

// Re-stream with the current selection. The buffer is cleared so lines from
// the previous selection don't interleave with the new one.
function restream(): void {
  if (!props.source) return;
  applyControls(liveSource);
  const params = { ...liveSource.params };
  if (cfg.value?.allowPrevious)
    params.previous = previous.value ? "true" : "false";
  if (cfg.value?.since) {
    if (since.value && since.value !== "all") params.since = since.value;
    else delete params.since;
  }
  if (cfg.value?.tail && tail.value) params.tail = tail.value;
  delete params.cursor;
  resumeCursor = undefined;
  liveSource.params = params;
  autoResume.reset();
  clearLines();
  following.value = true;
  void onReconnect();
}

function togglePrevious(): void {
  previous.value = !previous.value;
  restream();
}

async function copyVisible(): Promise<void> {
  if (!visible.value.length) {
    notify.info("Nothing to copy", "No log lines are shown.");
    return;
  }
  const ok = await writeClipboardText(
    logFileText(visible.value, timestamps.value),
  );
  if (ok) {
    notify.success(
      "Copied",
      `${visible.value.length.toLocaleString()} lines are on the clipboard.`,
    );
  } else {
    notify.error("Copy failed", "The browser refused clipboard access.");
  }
}

function download(scope: "all" | "visible"): void {
  const chosen = scope === "all" ? lines.value : visible.value;
  if (!chosen.length) {
    notify.info("Nothing to download", "No log lines are loaded yet.");
    return;
  }
  const name = props.resource?.name ?? props.record?.name;
  saveText(
    logFileText(chosen, timestamps.value),
    logFileName(typeof name === "string" ? name : undefined),
  );
}

const hasLines = computed(() => lines.value.length > 0);
const showInitialLoader = computed(
  () => !hasLines.value && status.value === "connecting",
);
const emptyText = computed(() =>
  status.value === "open" ? "Waiting for log lines…" : "No log lines received.",
);

void loadControls();
</script>

<template>
  <div class="flex h-full flex-col bg-surface-0 dark:bg-surface-950">
    <StreamStatusBar
      :status="barStatus"
      :error="error"
      :reconnecting="reconnecting || resumeWaiting"
      :note="statusNote"
      :settled="settled"
      :reconnect-label="
        resumePhase === 'restarting' ? 'Reconnect now' : 'Reconnect'
      "
      can-reconnect
      @reconnect="manualReconnect"
    />
    <LogToolbar
      v-model:text="query.text"
      v-model:regex="query.regex"
      v-model:case-sensitive="query.caseSensitive"
      v-model:levels="query.levels"
      v-model:timestamps="timestamps"
      v-model:wrap="wrap"
      v-model:following="following"
      :match-count="visible.length"
      :total-count="lines.length"
      :filtering="matcher.active"
      :error="matcher.error"
      :has-timestamps="sawTimestamp"
      @clear="clearLines"
      @download="download"
      @copy="copyVisible"
    >
      <template #controls>
        <div v-if="sources.length > 1" class="w-44 max-w-full min-w-0">
          <MultiSelect
            v-model="query.sources"
            :options="sources"
            placeholder="All sources"
            aria-label="Filter by source"
            size="small"
            filter
            :max-selected-labels="1"
            selected-items-label="{0} sources"
            data-test="log-sources"
          >
            <template #option="{ option }">
              <span :class="sourceClass(option)">{{ option }}</span>
            </template>
          </MultiSelect>
        </div>
        <template v-for="ctrl in controls" :key="ctrl.param">
          <div
            v-if="controlVisible(ctrl.param)"
            class="w-40 max-w-full min-w-0"
          >
            <Select
              v-model="controlValues[ctrl.param]"
              :options="controlOptions[ctrl.param] ?? []"
              option-label="label"
              option-value="value"
              :placeholder="ctrl.label"
              :aria-label="ctrl.label"
              size="small"
              @change="restream"
            />
          </div>
        </template>
      </template>
      <template #range>
        <LogRangePicker
          v-model:since="since"
          v-model:tail="tail"
          :show-since="Boolean(cfg?.since)"
          :show-tail="Boolean(cfg?.tail)"
          :keep="MAX_LINES"
          @change="restream"
        />
        <Button
          v-if="cfg?.allowPrevious"
          type="button"
          size="small"
          :severity="previous ? 'primary' : 'secondary'"
          :label="previous ? 'Previous (on)' : 'Previous'"
          :aria-pressed="previous"
          title="Show logs from the previous (crashed) container instance"
          @click="togglePrevious"
        />
      </template>
    </LogToolbar>
    <LogViewport
      v-model:following="following"
      :lines="visible"
      :wrap="wrap"
      :timestamps="timestamps"
      :pattern="matcher.pattern"
      :new-lines="newLines"
      :new-lines-limit="MAX_LINES"
      @expand="expanded = $event"
    >
      <PanelLoader v-if="showInitialLoader" />
      <div v-else-if="!hasLines" class="px-3 text-muted-color">
        {{ emptyText }}
      </div>
      <div v-else-if="!visible.length" class="px-3 text-muted-color">
        No matching log lines.
      </div>
    </LogViewport>
    <LogLineDialog :line="expanded" @close="expanded = null" />
  </div>
</template>
