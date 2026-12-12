<script setup lang="ts">
import { computed, onErrorCaptured, provide, ref } from "vue";
import { usePanelRecordingResolver } from "@/panels/core/recording";
import PanelError from "@/panels/shared/PanelError.vue";
import { useScopeStore } from "@/stores/scope";
import type {
  Action,
  DataSource,
  PanelType,
  ResourceIdentity,
  Row,
} from "@/types/projection";
import type { RecordingDescriptor } from "@/composables/useRecordingControl";
import { resolvePanel } from "./registry";
import FallbackPanel from "./FallbackPanel.vue";
import { panelConfigError, usePanelConfigSchemas } from "./config";
import { providePanelLive } from "@/composables/panelLifecycle";
import {
  isFatalPanelError,
  isPanelLoadError,
  panelRetryKey,
} from "./panelErrors";
import { provideCloseScope } from "./closeGuard";

const props = defineProps<{
  panel: PanelType;
  connectionId: string;
  source?: DataSource;
  config?: Record<string, unknown>;
  recording?: RecordingDescriptor | null;
  resource?: ResourceIdentity | null;
  record?: Row | null;
  actions?: Action[];
  panelInstanceKey?: string;
  title?: string;
  pinned?: boolean;
  closeScope?: string;
}>();
const emit = defineEmits<{
  actionDone: [action: Action, result?: Record<string, unknown>];
  select: [row: Row];
  close: [];
}>();

provideCloseScope(() => props.closeScope);

const component = computed(() => resolvePanel(props.panel));
const configSchemas = usePanelConfigSchemas();
const configError = computed(() =>
  panelConfigError(props.panel, props.config, configSchemas.value),
);
const recordingResolver = usePanelRecordingResolver();
const panelRecording = computed(() =>
  props.recording === undefined
    ? recordingResolver(props.source)
    : props.recording,
);
const scope = useScopeStore();
const panelKey = computed(
  () =>
    props.panelInstanceKey ??
    JSON.stringify({
      panel: props.panel,
      connectionId: props.connectionId,
      source: props.source,
      resource: props.resource?.uid,
      record: props.record,
      scope: scope.key(props.connectionId),
    }),
);

providePanelLive({
  title: computed(() => props.title),
  pinned: computed(() => props.pinned ?? false),
});

const crash = ref<string | null>(null);
const attempt = ref(0);

function retry(): void {
  crash.value = null;
  attempt.value += 1;
}

provide(panelRetryKey, retry);

onErrorCaptured((err, _instance, info) => {
  if (isPanelLoadError(info)) return false;
  if (!isFatalPanelError(info)) return;
  crash.value =
    (err instanceof Error && err.message) || "This panel failed to render.";
  return false;
});

function onActionDone(action: Action, result?: Record<string, unknown>): void {
  emit("actionDone", action, result);
}

function onSelect(row: Row): void {
  emit("select", row);
}
</script>

<template>
  <PanelError v-if="configError" :message="configError" />
  <PanelError
    v-else-if="crash"
    :message="`This panel stopped working: ${crash}`"
    retryable
    @retry="retry"
  />
  <component
    :is="component"
    v-else-if="component"
    :key="`${panelKey}#${attempt}`"
    :connection-id="connectionId"
    :panel-key="panelKey"
    :source="source"
    :config="config"
    :recording="panelRecording"
    :resource="resource"
    :record="record"
    :actions="actions"
    @action-done="onActionDone"
    @select="onSelect"
    @close="emit('close')"
  />
  <FallbackPanel v-else :panel="panel" />
</template>
