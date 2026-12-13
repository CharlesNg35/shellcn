<script setup lang="ts">
import { computed, nextTick, ref, watch } from "vue";
import Dialog from "primevue/dialog";
import Select from "primevue/select";
import InputText from "primevue/inputtext";
import Button from "primevue/button";
import Tag from "primevue/tag";
import Tooltip from "primevue/tooltip";
import { useRouter } from "vue-router";
import { ApiError } from "../api/client";
import { connectionsApi } from "../api/connections";
import type { ConnectionTestResult } from "../api/connections";
import { connectErrorView } from "../panels/connect/connectError";
import { ENVIRONMENTS } from "./identity/environment";
import { useAiProvidersStore } from "../stores/aiProviders";
import { useConnectionsStore } from "../stores/connections";
import { useNotify } from "../composables/useNotify";
import SchemaForm from "../panels/form/SchemaForm.vue";
import { mergeSchemaDefaults } from "../panels/form/defaults";
import ProtocolPicker from "./ProtocolPicker.vue";
import AppIcon from "./AppIcon.vue";
import SkeletonList from "./SkeletonList.vue";
import ConnectionAiSettings from "./ConnectionAiSettings.vue";
import RoleGate from "./RoleGate.vue";
import { useAuthStore } from "../stores/auth";
import { useDirtyGuard } from "../panels/shared/useDirtyGuard";
import {
  dialogRoot,
  btnPrimary,
  btnGhost,
  fieldError,
  fieldHelp,
  fieldLabel,
} from "../primevue/preset";
import { RecordingFormat, TRANSPORT_DIRECT } from "../types/projection";
import type {
  ConnectionDetail,
  PluginProjection,
  RecordingClass,
  Transport,
} from "../types/projection";

const props = defineProps<{
  visible: boolean;
  connectionId?: string | null;
  presetProtocol?: string | null;
}>();
const emit = defineEmits<{
  "update:visible": [value: boolean];
  saved: [payload: { id: string; created: boolean }];
}>();

const conns = useConnectionsStore();
const auth = useAuthStore();
const notify = useNotify();
const router = useRouter();
const vTooltip = Tooltip;

const isEdit = computed(() => Boolean(props.connectionId));
const protocol = ref("");
const selectedPlugin = computed(
  () => conns.plugins.find((p) => p.name === protocol.value) ?? null,
);
const projection = ref<PluginProjection | null>(null);
const name = ref("");
const nameError = ref<string | null>(null);
const transport = ref<Transport>(TRANSPORT_DIRECT);
const configModel = ref<Record<string, unknown>>({});
const secretsSet = ref<Record<string, boolean>>({});
const credentialStates = ref<ConnectionDetail["credentials"]>({});
const recordingModel = ref<Record<string, string>>({});
const aiMode = ref("");
const aiAllowDestructive = ref(false);
const aiAutoApprove = ref(false);
const environment = ref("");
const loading = ref(false);
const busy = ref(false);
const testing = ref(false);
const testResult = ref<ConnectionTestResult | null>(null);
const testStale = ref(false);
const environmentChoices = [
  { label: "None", value: "" },
  ...ENVIRONMENTS.map((e) => ({ label: e.label, value: e.value })),
];
const testView = computed(() => {
  const r = testResult.value;
  if (!r || r.ok) return null;
  return connectErrorView(r.message ?? "", r.cause);
});

// AI availability comes from the shared, cached provider store (loaded lazily
// when the dialog opens) instead of a per-instance fetch on every mount.
const aiProviders = useAiProvidersStore();
const aiConfigured = computed(() => aiProviders.available);
const formRef = ref<{
  submit: () => void;
  collect: () => {
    value: Record<string, unknown>;
    preserveCredentials: string[];
  } | null;
  validate: () => boolean;
  showErrors: (fields: ApiError["fields"]) => void;
  runProbeFor: (fields: ApiError["fields"]) => boolean;
  isDirty: () => boolean;
} | null>(null);
const nameInput = ref<{ $el: HTMLInputElement } | null>(null);
const initialName = ref("");

const { confirmBeforeDiscard } = useDirtyGuard({
  isDirty: () =>
    !busy.value &&
    (name.value !== initialName.value || Boolean(formRef.value?.isDirty())),
  header: "Discard this connection?",
  message: "Your changes to this connection have not been saved.",
});

const transportChoices = computed(() =>
  (projection.value?.supportedTransports ?? [TRANSPORT_DIRECT]).map((t) => ({
    label: t === "agent" ? "Agent" : "Direct",
    value: t,
  })),
);
const transportLabel = computed(
  () =>
    transportChoices.value.find((choice) => choice.value === transport.value)
      ?.label ?? (transport.value === "agent" ? "Agent" : "Direct"),
);
const transportTooltip = computed(() => ({
  value: `Transport: ${transportLabel.value}`,
  showDelay: 300,
}));
const schemaContext = computed(() => ({
  $protocol: protocol.value,
  $transport: transport.value,
}));

// Shown only when the plugin declares support; never inferred from a panel type.
const recordingClasses = computed(() => projection.value?.recording ?? []);
const recordingLabels: Record<RecordingClass, string> = {
  terminal: "Terminal session",
  desktop: "Desktop / screen",
};
const policyChoices = [
  { label: "Off", value: "disabled" },
  { label: "On demand", value: "manual" },
  { label: "Always", value: "auto" },
];
function recordingLabel(c: RecordingClass): string {
  return recordingLabels[c] ?? c;
}
function policyFor(c: RecordingClass): string {
  return recordingModel.value[c] ?? "disabled";
}
function setPolicy(c: RecordingClass, value: string): void {
  recordingModel.value = { ...recordingModel.value, [c]: value };
}

function reset(): void {
  initialName.value = "";
  protocol.value = "";
  projection.value = null;
  name.value = "";
  nameError.value = null;
  transport.value = TRANSPORT_DIRECT;
  configModel.value = {};
  secretsSet.value = {};
  credentialStates.value = {};
  recordingModel.value = {};
  aiMode.value = "";
  aiAllowDestructive.value = false;
  aiAutoApprove.value = false;
  environment.value = "";
  testResult.value = null;
  testStale.value = false;
}

async function selectPlugin(nextProtocol: string): Promise<void> {
  protocol.value = nextProtocol;
  projection.value = await conns.projection(nextProtocol);
  transport.value = projection.value.supportedTransports[0] ?? TRANSPORT_DIRECT;
  configModel.value = mergeSchemaDefaults(projection.value.config);
  recordingModel.value = {};
}

// Return to the protocol picker (the breadcrumb "back"), discarding the
// protocol-specific config but keeping the name the user may have typed.
function clearProtocol(): void {
  protocol.value = "";
  projection.value = null;
  configModel.value = {};
  secretsSet.value = {};
  credentialStates.value = {};
  recordingModel.value = {};
  nameError.value = null;
}

const version = ref(0);
// The save failed over a newer version; reloading drops what was typed.
const { confirmBeforeDiscard: confirmReload } = useDirtyGuard({
  isDirty: () => true,
  header: "Reload the latest?",
  message:
    "Reloading shows the connection as it is saved now and discards the edits you made here.",
  acceptLabel: "Discard and reload",
});

// isStale: the server refused the save because the connection changed since
// this form loaded it.
function isStale(e: unknown): e is ApiError {
  return e instanceof ApiError && e.status === 409 && e.fields.length === 0;
}

async function loadForEdit(id: string): Promise<void> {
  loading.value = true;
  try {
    const detail = await connectionsApi.get(id);
    version.value = detail.version ?? 0;
    name.value = detail.name;
    initialName.value = detail.name;
    transport.value = detail.transport;
    secretsSet.value = Object.fromEntries(
      Object.entries(detail.secrets ?? {}).map(([k, v]) => [k, v === "set"]),
    );
    credentialStates.value = detail.credentials ?? {};
    recordingModel.value = { ...(detail.recording ?? {}) };
    aiMode.value = detail.aiMode ?? "";
    aiAllowDestructive.value = detail.aiAllowDestructive ?? false;
    aiAutoApprove.value = detail.aiAutoApprove ?? false;
    environment.value = detail.environment ?? "";
    protocol.value = detail.protocol;
    projection.value = await conns.projection(detail.protocol);
    configModel.value = mergeSchemaDefaults(
      projection.value.config,
      detail.config,
    );
  } finally {
    loading.value = false;
  }
}

watch(
  () => props.visible,
  (open) => {
    if (!open) return;
    reset();
    void aiProviders.load().catch(() => {});
    if (props.connectionId) void loadForEdit(props.connectionId);
    else if (props.presetProtocol)
      void selectPlugin(props.presetProtocol)
        .then(focusName)
        .catch(clearProtocol);
  },
  { immediate: true },
);

// A preset protocol skips the picker, so the next thing to fill is the name.
// The dialog also focuses [autofocus] after its enter transition, which covers
// a protocol that loads before the dialog finishes opening.
async function focusName(): Promise<void> {
  await nextTick();
  nameInput.value?.$el?.focus();
}

function close(): void {
  emit("update:visible", false);
}

function requestClose(): void {
  void confirmBeforeDiscard(close);
}

function onVisibleChange(open: boolean): void {
  if (!open) requestClose();
}

async function openMarketplace(): Promise<void> {
  close();
  await router.push({ name: "protocols", query: { tab: "market" } });
}

function requestSubmit(): void {
  nameError.value = name.value.trim() ? null : "Name is required.";
  if (nameError.value) {
    formRef.value?.validate();
    nameInput.value?.$el?.focus();
    return;
  }
  formRef.value?.submit();
}

async function testConnection(): Promise<void> {
  const collected = formRef.value?.collect();
  if (!collected || !protocol.value) return;
  testing.value = true;
  testStale.value = false;
  try {
    testResult.value = await connectionsApi.test({
      protocol: protocol.value,
      transport: transport.value,
      connectionId: props.connectionId ?? undefined,
      config: collected.value,
      preserveCredentials: collected.preserveCredentials,
    });
  } catch (e) {
    if (e instanceof ApiError && e.fields.length) {
      formRef.value?.showErrors(e.fields);
    }
    testResult.value = { ok: false, message: (e as Error).message };
  } finally {
    testing.value = false;
  }
}

// A stale result stays in place (dimmed) so the footer never shifts under the
// pointer while the user is editing.
watch(
  [configModel, transport],
  () => {
    if (!testing.value) testStale.value = true;
  },
  { deep: true },
);

async function onConfig(
  config: Record<string, unknown>,
  meta: { preserveCredentials?: string[] } = {},
): Promise<void> {
  busy.value = true;
  try {
    if (isEdit.value && props.connectionId) {
      const updated = await conns.updateConnection(props.connectionId, {
        name: name.value.trim(),
        transport: transport.value,
        config,
        preserveCredentials: meta.preserveCredentials ?? [],
        recording: recordingModel.value,
        aiMode: aiMode.value,
        aiAllowDestructive: aiAllowDestructive.value,
        aiAutoApprove: aiAutoApprove.value,
        environment: environment.value,
        version: version.value,
      });
      notify.success("Connection updated", updated.name);
      if (updated.adminSettingsCleared?.length) {
        notify.warn(
          "Admin settings cleared",
          `${updated.adminSettingsCleared.join(", ")} were set for the connection's previous target. An administrator sets them again for the new one.`,
        );
      }
      emit("saved", { id: props.connectionId, created: false });
    } else {
      const created = await conns.createConnection({
        name: name.value.trim(),
        protocol: protocol.value,
        transport: transport.value,
        config,
        preserveCredentials: [],
        recording: recordingModel.value,
        aiMode: aiMode.value,
        aiAllowDestructive: aiAllowDestructive.value,
        aiAutoApprove: aiAutoApprove.value,
        environment: environment.value,
      });
      notify.success("Connection created", created.name);
      emit("saved", { id: created.id, created: true });
    }
    close();
  } catch (e) {
    if (isEdit.value && isStale(e)) {
      notify.stale("Could not save connection", e.message, () => {
        const id = props.connectionId;
        if (id) void confirmReload(() => loadForEdit(id));
      });
      return;
    }
    if (e instanceof ApiError && (e.status === 400 || e.status === 409)) {
      if (e.fields.length) formRef.value?.showErrors(e.fields);
      if (formRef.value?.runProbeFor(e.fields)) return;
      notify.error(
        "Could not save connection",
        e.fields.length
          ? "Fix the highlighted fields and try again."
          : e.message,
      );
    }
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <Dialog
    :visible="visible"
    modal
    :header="isEdit ? 'Edit connection' : 'Add connection'"
    :closable="!busy"
    :close-on-escape="!busy"
    :pt="{
      root: dialogRoot('max-w-lg'),
      content: 'min-h-0 max-h-[70vh] overflow-auto p-5',
      footer:
        'flex shrink-0 flex-col gap-2 border-t border-surface-200 px-5 py-3.5 dark:border-surface-800',
    }"
    @update:visible="onVisibleChange"
  >
    <div v-if="loading" role="status" aria-label="Loading connection">
      <SkeletonList :rows="7" />
    </div>

    <div v-else class="flex min-w-0 flex-col gap-5">
      <div v-if="!isEdit && !protocol" class="flex min-w-0 flex-col gap-1.5">
        <div class="flex items-center justify-between gap-3">
          <label
            class="text-sm font-medium text-surface-700 dark:text-surface-200"
          >
            Protocol
            <span class="font-normal text-muted-color"
              >({{ conns.plugins.length }})</span
            >
            <span class="text-red-500">*</span>
          </label>
          <RoleGate admin>
            <Button
              type="button"
              size="small"
              severity="secondary"
              variant="link"
              class="shrink-0 !px-0 !py-0 text-xs"
              @click="openMarketplace"
            >
              <AppIcon :icon="{ type: 'lucide', value: 'store' }" :size="13" />
              View more
            </Button>
          </RoleGate>
        </div>
        <ProtocolPicker
          :model-value="protocol"
          :plugins="conns.plugins"
          @update:model-value="selectPlugin"
        />
      </div>

      <div
        v-else-if="!projection"
        role="status"
        aria-label="Loading configuration"
      >
        <SkeletonList :rows="7" />
      </div>

      <template v-if="projection">
        <nav
          aria-label="Breadcrumb"
          class="flex min-w-0 items-center justify-between gap-3 text-sm"
        >
          <span class="inline-flex min-w-0 items-center gap-1.5">
            <Button v-if="!isEdit" link @click="clearProtocol">
              Protocols
            </Button>
            <span v-if="!isEdit" class="text-muted-color" aria-hidden="true"
              >/</span
            >
            <span
              class="inline-flex min-w-0 items-center gap-1.5 font-medium text-surface-900 dark:text-surface-100"
            >
              <AppIcon
                :icon="selectedPlugin?.icon ?? projection.icon"
                :size="15"
              />
              <span class="truncate">{{
                selectedPlugin?.title ?? projection.title
              }}</span>
            </span>
          </span>
          <Tag
            v-tooltip.bottom="transportTooltip"
            :value="transportLabel"
            severity="secondary"
            class="shrink-0 cursor-default"
            :aria-label="transportTooltip.value"
          />
        </nav>

        <div class="flex min-w-0 flex-col gap-1.5">
          <label for="conn-name" :class="fieldLabel">
            Name <span class="text-rose-500" aria-hidden="true">*</span>
          </label>
          <InputText
            id="conn-name"
            ref="nameInput"
            :autofocus="Boolean(presetProtocol) && !isEdit"
            :model-value="name"
            placeholder="e.g. prod-web-01"
            aria-required="true"
            :invalid="Boolean(nameError)"
            :aria-describedby="nameError ? 'conn-name-error' : undefined"
            @update:model-value="
              ((name = $event ?? ''), nameError && (nameError = null))
            "
            @keydown.enter.prevent="requestSubmit"
          />
          <p v-if="nameError" id="conn-name-error" :class="fieldError">
            <AppIcon
              :icon="{ type: 'lucide', value: 'circle-alert' }"
              :size="13"
              class="mt-px shrink-0"
            />
            <span>{{ nameError }}</span>
          </p>
        </div>

        <div class="flex min-w-0 flex-col gap-1.5">
          <label for="conn-environment" :class="fieldLabel">
            Environment
          </label>
          <Select
            input-id="conn-environment"
            :model-value="environment"
            :options="environmentChoices"
            option-label="label"
            placeholder="None"
            option-value="value"
            aria-describedby="conn-environment-help"
            @update:model-value="environment = $event"
          />
          <p id="conn-environment-help" :class="fieldHelp">
            Tags the connection everywhere it appears. Production shows a
            warning before you connect.
          </p>
        </div>

        <div
          v-if="transportChoices.length > 1"
          class="flex min-w-0 flex-col gap-1.5"
        >
          <label
            class="text-sm font-medium text-surface-700 dark:text-surface-200"
          >
            Transport
          </label>
          <Select
            :model-value="transport"
            :options="transportChoices"
            option-label="label"
            option-value="value"
            @update:model-value="transport = $event"
          />
        </div>
        <SchemaForm
          :key="`${protocol}:${isEdit ? 'edit' : 'create'}`"
          ref="formRef"
          :schema="projection.config"
          :model-value="configModel"
          :secrets-set="secretsSet"
          :credential-states="credentialStates"
          :context="schemaContext"
          :protocol="protocol"
          :probe-transport="transport"
          :probe-connection-id="connectionId"
          :admin-only-locked="!auth.isAdmin"
          @update:model-value="configModel = $event"
          @submit="onConfig"
        />

        <fieldset
          v-if="recordingClasses.length"
          class="flex min-w-0 flex-col gap-3 rounded-md border border-surface-200 p-3 dark:border-surface-700"
        >
          <legend
            class="flex items-center gap-1.5 px-1 text-sm font-medium text-surface-700 dark:text-surface-200"
          >
            <AppIcon :icon="{ type: 'lucide', value: 'video' }" :size="14" />
            Recording Policy
          </legend>
          <div
            v-for="cap in recordingClasses"
            :key="cap.class"
            class="flex items-center justify-between gap-3"
          >
            <div class="flex min-w-0 flex-col">
              <span class="text-sm text-surface-700 dark:text-surface-200">{{
                recordingLabel(cap.class)
              }}</span>
              <span
                v-if="
                  cap.formats.includes(RecordingFormat.WebmCanvas) &&
                  !cap.authoritative
                "
                class="text-xs text-amber-600 dark:text-amber-400"
              >
                Browser capture. Not compliance-grade.
              </span>
            </div>
            <div class="w-36 shrink-0">
              <Select
                :model-value="policyFor(cap.class)"
                :options="policyChoices"
                option-label="label"
                option-value="value"
                :aria-label="`Recording for ${recordingLabel(cap.class)}`"
                @update:model-value="setPolicy(cap.class, $event)"
              />
            </div>
          </div>
        </fieldset>

        <ConnectionAiSettings
          :configured="aiConfigured"
          :mode="aiMode"
          :allow-destructive="aiAllowDestructive"
          :auto-approve="aiAutoApprove"
          @update:mode="aiMode = $event"
          @update:allow-destructive="aiAllowDestructive = $event"
          @update:auto-approve="aiAutoApprove = $event"
        />
      </template>
    </div>

    <template #footer>
      <div
        class="flex w-full min-w-0 flex-col gap-2 transition-opacity"
        :class="testStale ? 'opacity-60' : ''"
        aria-live="polite"
        data-test="connection-test-result"
        :data-stale="testStale || undefined"
      >
        <p
          v-if="testResult?.ok"
          class="flex items-center gap-1.5 text-sm text-emerald-700 dark:text-emerald-400"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'circle-check' }"
            :size="15"
          />
          Connection succeeded<span v-if="testResult.latencyMs !== undefined">
            in {{ testResult.latencyMs }} ms</span
          ><span v-if="testStale" class="text-muted-color">
            · settings changed, test again</span
          >
        </p>
        <div
          v-else-if="testView"
          class="flex min-w-0 items-start gap-1.5 text-sm"
          :class="
            testResult?.trust
              ? 'text-amber-700 dark:text-amber-400'
              : 'text-rose-600 dark:text-rose-400'
          "
        >
          <AppIcon
            :icon="{
              type: 'lucide',
              value: testResult?.trust
                ? 'shield-question-mark'
                : 'circle-alert',
            }"
            :size="15"
            class="mt-0.5 shrink-0"
          />
          <span class="min-w-0">
            <span class="font-medium">{{ testView.title }}.</span>
            {{ testView.hint }}
            <span v-if="testStale" class="text-muted-color"
              >Settings changed, test again.</span
            >
            <span
              v-if="testView.detail"
              class="mt-0.5 block truncate text-xs text-muted-color"
              :title="testView.detail"
              >{{ testView.detail }}</span
            >
          </span>
        </div>
      </div>
      <div class="flex w-full flex-wrap justify-end gap-2">
        <Button
          v-if="projection"
          type="button"
          severity="secondary"
          outlined
          class="mr-auto"
          data-test="test-connection"
          :disabled="busy || testing"
          @click="testConnection"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'plug-zap' }"
            :size="15"
            :loading="testing"
          />
          {{ testing ? "Testing…" : "Test connection" }}
        </Button>
        <Button
          type="button"
          :disabled="busy"
          :pt="{ root: btnGhost }"
          @click="requestClose"
        >
          Cancel
        </Button>
        <Button
          type="button"
          :disabled="busy || !projection"
          :pt="{ root: btnPrimary }"
          @click="requestSubmit"
        >
          <AppIcon
            :icon="{
              type: 'lucide',
              value: isEdit ? 'pencil' : 'plus',
            }"
            :size="15"
            :loading="busy"
          />
          {{ isEdit ? "Save changes" : "Create connection" }}
        </Button>
      </div>
    </template>
  </Dialog>
</template>
