<script setup lang="ts">
import { computed, ref, watch } from "vue";
import Dialog from "primevue/dialog";
import Button from "primevue/button";
import { ApiError } from "../api/client";
import { connectionsApi } from "../api/connections";
import { useConnectionsStore } from "../stores/connections";
import { useNotify } from "../composables/useNotify";
import { useDirtyGuard } from "../panels/shared/useDirtyGuard";
import SchemaForm from "../panels/form/SchemaForm.vue";
import SkeletonList from "./SkeletonList.vue";
import { dialogRoot } from "../primevue/preset";
import type { Schema } from "../types/projection";

// An administrator's view of another user's connection: only the settings the
// plugin marks admin-only, saved through the connection's update route.
const props = defineProps<{ visible: boolean; connectionId: string }>();
const emit = defineEmits<{ "update:visible": [value: boolean] }>();

const conns = useConnectionsStore();
const notify = useNotify();
const loading = ref(false);
const busy = ref(false);
const name = ref("");
const owner = ref("");
const protocol = ref("");
const transport = ref("");
const version = ref(0);
const { confirmBeforeDiscard: confirmReload } = useDirtyGuard({
  isDirty: () => true,
  header: "Reload the latest?",
  message:
    "Reloading shows the settings as they are saved now and discards the edits you made here.",
  acceptLabel: "Discard and reload",
});
const schema = ref<Schema | null>(null);
const model = ref<Record<string, unknown>>({});
const formRef = ref<InstanceType<typeof SchemaForm> | null>(null);

const header = computed(() =>
  name.value ? `Admin settings: ${name.value}` : "Admin settings",
);

async function load(): Promise<void> {
  loading.value = true;
  schema.value = null;
  try {
    const detail = await connectionsApi.get(props.connectionId);
    name.value = detail.name;
    protocol.value = detail.protocol;
    transport.value = detail.transport;
    version.value = detail.version ?? 0;
    owner.value =
      conns.connections.find((c) => c.id === props.connectionId)?.ownerName ??
      "";
    const projection = await conns.projection(detail.protocol);
    schema.value = {
      ...projection.config,
      groups: projection.config.groups
        .map((g) => ({ ...g, fields: g.fields.filter((f) => f.adminOnly) }))
        .filter((g) => g.fields.length > 0),
    };
    model.value = { ...detail.config };
  } catch (e) {
    notify.error("Could not load admin settings", (e as Error).message);
    emit("update:visible", false);
  } finally {
    loading.value = false;
  }
}

watch(
  () => props.visible,
  (open) => {
    if (open) void load();
  },
  { immediate: true },
);

async function save(value: Record<string, unknown>): Promise<void> {
  busy.value = true;
  try {
    await connectionsApi.updateAdminSettings(props.connectionId, {
      name: name.value,
      config: value,
      version: version.value,
    });
    notify.success("Admin settings saved", name.value);
    emit("update:visible", false);
  } catch (e) {
    if (e instanceof ApiError && e.status === 409 && !e.fields.length) {
      notify.stale(
        "Could not save admin settings",
        e.message,
        () => void confirmReload(load),
      );
      return;
    }
    if (e instanceof ApiError && e.fields.length) {
      formRef.value?.showErrors(e.fields);
      if (formRef.value?.runProbeFor(e.fields)) return;
    }
    notify.error("Could not save admin settings", (e as Error).message);
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <Dialog
    :visible="visible"
    modal
    :header="header"
    :closable="!busy"
    :close-on-escape="!busy"
    :pt="{ root: dialogRoot('max-w-lg'), content: 'p-5' }"
    @update:visible="emit('update:visible', $event)"
  >
    <SkeletonList v-if="loading || !schema" />
    <template v-else>
      <p class="mb-4 text-sm text-muted-color" data-test="admin-settings-note">
        These settings widen what this connection can reach, so only an
        administrator changes them.
        <template v-if="owner">
          {{ owner }} owns the connection and changes everything else.
        </template>
        <template v-else>Its owner changes everything else.</template>
        Each change is audited.
      </p>
      <SchemaForm
        ref="formRef"
        :schema="schema"
        :model-value="model"
        :protocol="protocol"
        :probe-transport="transport"
        :probe-connection-id="connectionId"
        @update:model-value="model = $event"
        @submit="save"
      />
    </template>
    <template #footer>
      <Button
        text
        severity="secondary"
        label="Cancel"
        :disabled="busy"
        @click="emit('update:visible', false)"
      />
      <Button
        label="Save admin settings"
        data-test="admin-settings-save"
        :loading="busy"
        :disabled="busy || loading || !schema"
        :aria-busy="busy ? true : undefined"
        @click="formRef?.submit()"
      />
    </template>
  </Dialog>
</template>
