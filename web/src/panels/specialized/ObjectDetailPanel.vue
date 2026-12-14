<script setup lang="ts">
import { fetchPanelDoc } from "@/panels/shared/panelSource";
import { isRowMeta, withRowRef } from "@/types/projection";
import { usePanelActive } from "@/composables/panelLifecycle";
import { computed, onUnmounted, ref, watch } from "vue";
import ObjectDetailFacts from "./ObjectDetailFacts.vue";
import Panel from "primevue/panel";
import Button from "primevue/button";
import Message from "primevue/message";
import { fetchDoc, resolveParams } from "@/api/dataSource";
import type {
  ObjectDetailField,
  ObjectDetailPanelConfig,
  ObjectDetailSection,
  ResourceIdentity,
  Row,
} from "@/types/projection";
import type { PanelProps } from "../core/types";
import PanelError from "../shared/PanelError.vue";
import SkeletonList from "@/components/SkeletonList.vue";
import AppIcon from "@/components/AppIcon.vue";
import CodeTextEditor from "../shared/CodeTextEditor.vue";
import ObjectDetailFieldRow from "./ObjectDetailFieldRow.vue";
import ObjectDetailStats from "./ObjectDetailStats.vue";
import { SectionLayout } from "@/types/projection";
import { useEmbedded } from "../core/embedded";
import {
  formatFieldValue,
  fullRowKeys,
  humanize,
  isTimeField,
  valueFor,
} from "./objectDetailFormat";
import { useRelativeClock } from "../shared/useRelativeClock";
import { useLiveObject } from "../shared/useLiveObject";
import WatchEndedBar from "../shared/WatchEndedBar.vue";
import { useStaleWhileOffline } from "@/composables/useStaleWhileOffline";
import { useToast } from "primevue/usetoast";

const props = defineProps<PanelProps>();
// In a dashboard cell the header reloads the panel, so the toolbar only
// appears when it carries something else (the raw toggle).
const emit = defineEmits<{ select: [row: Row] }>();

const cfg = computed(
  () => (props.config as ObjectDetailPanelConfig | undefined) ?? {},
);
const copiedKey = ref<string | null>(null);
const revealed = ref<Record<string, string>>({});
const revealing = ref<string | null>(null);
const toast = useToast();
const mode = ref<"fields" | "raw">("fields");
let copiedTimer: ReturnType<typeof setTimeout> | undefined;

async function loadDetail(): Promise<unknown> {
  if (!props.source) return props.resource ?? {};
  return fetchPanelDoc(props, props.source);
}

function sourceParamsKey(): string {
  if (!props.source) return "";
  try {
    return JSON.stringify(
      resolveParams(props.source.params, {
        resource: props.resource,
        record: props.record,
      }),
    );
  } catch {
    return JSON.stringify(props.source.params ?? {});
  }
}

function loadKey(): string {
  return JSON.stringify([
    props.connectionId,
    props.resource?.uid,
    props.source?.routeId,
    sourceParamsKey(),
  ]);
}

const {
  data: doc,
  refreshing,
  error,
  showInitialLoader,
  blockingError,
  load,
  reset,
  deleted,
  watchEnded,
  reconnect: reconnectWatch,
} = useLiveObject<unknown>(
  props.connectionId,
  cfg.value.watch,
  { resource: props.resource, record: props.record },
  loadDetail,
  { initialValue: () => null, active: usePanelActive() },
);

const staleness = useStaleWhileOffline(() => props.connectionId);
watch(doc, (next) => {
  if (next !== null && !staleness.stale.value) staleness.markSeen();
});

function clearCopiedTimer(): void {
  if (copiedTimer) clearTimeout(copiedTimer);
  copiedTimer = undefined;
}

function record(): Row {
  return doc.value && typeof doc.value === "object" && !Array.isArray(doc.value)
    ? (doc.value as Row)
    : {};
}

const sections = computed<ObjectDetailSection[]>(() => {
  if (cfg.value.sections?.length) return cfg.value.sections;
  const fields = Object.keys(record())
    .filter((key) => !isRowMeta(key))
    .map((key) => ({ key, label: humanize(key) }));
  return [{ fields }];
});

const fullRowsBySection = computed(() => {
  const row = record();
  return new Map(
    sections.value.map((section) => [
      section,
      fullRowKeys(section.fields ?? [], (field) => valueFor(row, field)),
    ]),
  );
});

// In a dashboard card the card header already titles and reloads the panel,
// so sections render flat (a lone one untitled) and the refresh bar is dropped.
const embedded = useEmbedded();
const flatTitles = computed(() => sections.value.length > 1);

function redactedRawValue(): unknown {
  const source = doc.value;
  if (!source || typeof source !== "object" || Array.isArray(source)) {
    return source ?? {};
  }
  const copy: Row = { ...(source as Row) };
  for (const section of sections.value) {
    for (const field of section.fields ?? []) {
      if (field.redacted && field.key in copy) copy[field.key] = "********";
    }
  }
  return copy;
}

const now = useRelativeClock(() =>
  sections.value.some((s) => (s.fields ?? []).some(isTimeField)),
);

function openRelated(ref: ResourceIdentity): void {
  emit("select", withRowRef({}, ref));
}

const pretty = computed(() => JSON.stringify(redactedRawValue(), null, 2));

// Reveal goes through its own audited route; the value lives only in memory
// and is dropped whenever the object reloads.
async function reveal(field: ObjectDetailField): Promise<void> {
  if (!field.reveal) return;
  revealing.value = field.key;
  try {
    const res = await fetchDoc<{ value?: unknown }>(
      props.connectionId,
      { routeId: field.reveal, params: props.source?.params },
      { resource: props.resource, record: props.record },
    );
    revealed.value = {
      ...revealed.value,
      [field.key]: formatFieldValue(res?.value, field),
    };
  } catch (err) {
    toast.add({
      severity: "error",
      summary: `Could not reveal ${field.label ?? humanize(field.key)}`,
      detail: err instanceof Error ? err.message : String(err),
      life: 5000,
    });
  } finally {
    revealing.value = null;
  }
}

async function copy(field: ObjectDetailField): Promise<void> {
  const value = formatFieldValue(valueFor(record(), field), field);
  const label = field.label ?? humanize(field.key);
  if (value === "—") return;
  try {
    if (!navigator.clipboard) throw new Error("Clipboard unavailable");
    await navigator.clipboard.writeText(value);
  } catch (err) {
    toast.add({
      severity: "error",
      summary: `Could not copy ${label}`,
      detail: err instanceof Error ? err.message : String(err),
      life: 4000,
    });
    return;
  }
  copiedKey.value = field.key;
  clearCopiedTimer();
  copiedTimer = window.setTimeout(() => {
    copiedKey.value = null;
  }, 1500);
}

watch(
  loadKey,
  () => {
    revealed.value = {};
    reset();
    void load();
  },
  {
    immediate: true,
  },
);
onUnmounted(clearCopiedTimer);
</script>

<template>
  <div class="flex h-full flex-col">
    <WatchEndedBar :reason="watchEnded" @reconnect="reconnectWatch" />
    <div
      v-if="!embedded || cfg.rawToggle"
      class="flex flex-wrap items-center justify-between gap-2 border-b border-surface-200 px-3 py-2 dark:border-surface-800"
      data-test="object-detail-toolbar"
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
      <Button
        v-if="cfg.rawToggle"
        type="button"
        severity="secondary"
        :label="mode === 'fields' ? 'Raw' : 'Fields'"
        @click="mode = mode === 'fields' ? 'raw' : 'fields'"
      />
    </div>

    <Message v-if="deleted" severity="warn" class="m-3 mb-0">
      This resource no longer exists on the server.
    </Message>
    <span class="sr-only" aria-live="polite">{{
      copiedKey ? "Copied to clipboard" : ""
    }}</span>

    <div class="min-h-0 flex-1">
      <SkeletonList v-if="showInitialLoader" />
      <PanelError
        v-else-if="blockingError"
        :message="error ?? ''"
        retryable
        @retry="load"
      />
      <CodeTextEditor
        v-else-if="mode === 'raw'"
        :value="pretty"
        language="json"
        readonly
        aria-label="Raw object detail JSON"
      />
      <div
        v-else
        class="h-full overflow-auto"
        :class="embedded ? 'px-4 py-2' : 'p-4'"
      >
        <PanelError
          v-if="error"
          class="mb-4"
          :message="error"
          retryable
          @retry="load"
        />
        <div class="@container space-y-4">
          <template
            v-for="(section, index) in sections"
            :key="section.title ?? index"
          >
            <ObjectDetailFacts
              v-if="section.layout === SectionLayout.Facts"
              :fields="section.fields ?? []"
              :record="record()"
              :copied-key="copiedKey"
              :stale="staleness.stale.value"
              :stale-caption="staleness.caption.value"
              @copy="copy"
            />
            <component
              :is="embedded ? 'section' : Panel"
              v-else
              v-bind="
                embedded
                  ? { 'data-test': 'object-detail-flat' }
                  : { header: section.title }
              "
            >
              <h3
                v-if="embedded && flatTitles && section.title"
                class="mb-1 text-xs font-semibold tracking-wide text-muted-color uppercase"
              >
                {{ section.title }}
              </h3>
              <ObjectDetailStats
                v-if="section.layout === SectionLayout.Stats"
                :fields="section.fields ?? []"
                :record="record()"
                :stale="staleness.stale.value"
                :stale-caption="staleness.caption.value"
              />
              <dl v-else class="grid grid-cols-1 @4xl:grid-cols-2 @4xl:gap-x-6">
                <ObjectDetailFieldRow
                  v-for="field in section.fields ?? []"
                  :key="field.key"
                  :field="field"
                  :span="
                    fullRowsBySection.get(section)?.has(field.key)
                      ? 'full'
                      : 'half'
                  "
                  :record="record()"
                  :now="now"
                  :copied="copiedKey === field.key"
                  :revealed="revealed[field.key]"
                  :revealing="revealing === field.key"
                  @copy="copy"
                  @reveal="reveal"
                  @open="openRelated"
                />
              </dl>
            </component>
          </template>
        </div>
      </div>
    </div>
  </div>
</template>
