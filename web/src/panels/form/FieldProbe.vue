<script setup lang="ts">
import { computed, ref, watch } from "vue";
import Button from "primevue/button";
import Dialog from "primevue/dialog";
import Message from "primevue/message";
import { useToast } from "primevue/usetoast";
import { ApiError } from "@/api/client";
import { probeField, type ProbeResult } from "@/api/probe";
import AppIcon from "@/components/AppIcon.vue";
import { dialogRoot, fieldError } from "@/primevue/preset";
import type { Field } from "@/types/projection";
import { isEmpty } from "./condition";
import { useFormContext, type ProbeContext } from "./formContext";

const props = defineProps<{
  field: Field;
  context: ProbeContext;
}>();
const emit = defineEmits<{ apply: [value: unknown] }>();

const toast = useToast();
const busy = ref(false);
const error = ref<string | null>(null);
const result = ref<ProbeResult | null>(null);

const probe = computed(() => props.field.probe);
const missing = computed(() =>
  (probe.value?.requires ?? [])
    .filter((key) => isEmpty(props.context.values[key]))
    .map((key) => props.context.labels[key] ?? key),
);
// The plugin compares by identity (e.g. a fingerprint pin matches the full
// key); text comparison here would raise false "changed" alarms.
const comparison = computed<"match" | "changed" | "new">(() => {
  switch (result.value?.match) {
    case "same":
      return "match";
    case "changed":
      return "changed";
    default:
      return "new";
  }
});

async function run(): Promise<void> {
  if (!probe.value || missing.value.length) return;
  busy.value = true;
  error.value = null;
  try {
    result.value = await probeField(props.context.protocol, {
      field: props.field.key,
      config: props.context.values,
      transport: props.context.transport,
      connectionId: props.context.connectionId ?? undefined,
    });
  } catch (e) {
    const fieldMsg = e instanceof ApiError ? e.fields[0]?.message : undefined;
    error.value = fieldMsg ?? (e as Error).message;
  } finally {
    busy.value = false;
  }
}

const form = useFormContext();
watch(
  () => form?.probeRequest?.value,
  (req) => {
    if (req?.key === props.field.key && !busy.value) void run();
  },
);

function confirm(): void {
  if (!result.value) return;
  emit("apply", result.value.value);
  toast.add({
    severity: "success",
    summary: `${props.field.label} filled in`,
    detail: "Save the connection to keep it.",
    life: 4000,
  });
  result.value = null;
}
</script>

<template>
  <div v-if="probe" class="flex min-w-0 flex-col gap-1">
    <div class="flex flex-wrap items-center gap-2">
      <Button
        type="button"
        size="small"
        severity="secondary"
        variant="outlined"
        :label="probe.label"
        :loading="busy"
        :disabled="busy || missing.length > 0"
        @click="run"
      >
        <template #icon>
          <AppIcon
            :icon="{ type: 'lucide', value: 'key-round' }"
            :size="14"
            :loading="busy"
          />
        </template>
      </Button>
      <span v-if="missing.length" class="text-xs text-muted-color">
        Fill in {{ missing.join(", ") }} first.
      </span>
    </div>
    <p v-if="error" role="alert" :class="fieldError">
      <AppIcon
        :icon="{ type: 'lucide', value: 'circle-alert' }"
        :size="13"
        class="mt-px shrink-0"
      />
      <span>{{ error }}</span>
    </p>

    <Dialog
      :visible="Boolean(result)"
      modal
      :header="`Review ${field.label.toLowerCase()}`"
      :pt="{ root: dialogRoot('max-w-lg') }"
      @update:visible="(open) => !open && (result = null)"
    >
      <div v-if="result" class="flex min-w-0 flex-col gap-4 text-sm">
        <p v-if="result.summary" class="text-surface-700 dark:text-surface-200">
          {{ result.summary }}
        </p>
        <dl
          class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2 rounded-md border border-surface-200 bg-surface-50 p-3 dark:border-surface-800 dark:bg-surface-900/60"
        >
          <template v-for="d in result.details ?? []" :key="d.label">
            <dt class="text-muted-color">
              {{ d.label }}
            </dt>
            <dd
              class="font-mono text-xs break-all text-surface-900 select-all dark:text-surface-100"
            >
              {{ d.value }}
            </dd>
          </template>
        </dl>
        <Message
          v-if="result.note"
          :severity="
            comparison === 'match'
              ? 'success'
              : comparison === 'changed'
                ? 'error'
                : 'warn'
          "
          data-test="probe-note"
        >
          {{ result.note }}
        </Message>
        <Message v-else-if="comparison === 'match'" severity="success">
          This matches the key already pinned for this connection.
        </Message>
        <Message v-else-if="comparison === 'changed'" severity="error">
          This differs from the key currently pinned. The server may have been
          reinstalled, or someone may be intercepting the connection. Only
          replace the pinned key if you have verified the change.
        </Message>
        <Message v-else severity="warn">
          Compare the fingerprint with one obtained from a trusted source (for
          example the server console) before trusting it.
        </Message>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <Button
            v-if="comparison === 'match'"
            type="button"
            label="Done"
            autofocus
            @click="result = null"
          />
          <Button
            v-if="comparison !== 'match'"
            type="button"
            severity="secondary"
            variant="text"
            label="Cancel"
            autofocus
            @click="result = null"
          />
          <Button
            v-if="comparison !== 'match'"
            type="button"
            :severity="comparison === 'changed' ? 'danger' : undefined"
            :label="
              comparison === 'changed'
                ? 'Replace pinned key'
                : (probe.confirmLabel ?? 'Use this value')
            "
            @click="confirm"
          />
        </div>
      </template>
    </Dialog>
  </div>
</template>
