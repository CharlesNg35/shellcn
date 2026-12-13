<script setup lang="ts">
import { computed, nextTick, reactive, ref, toRef, useId, watch } from "vue";
import Button from "primevue/button";
import type {
  CredentialRefState,
  Field,
  Row,
  ResourceIdentity,
  Schema,
} from "@/types/projection";
import FormField from "./FormField.vue";
import { isEmpty, isVisible } from "./condition";
import { collectSchema, type FieldError } from "./collect";
import { defaultForField } from "./defaults";
import { provideFormContext, type ProbeContext } from "./formContext";
import { focusFirstInvalid, isImplicitSubmit } from "./formKeyboard";

const props = defineProps<{
  schema: Schema;
  modelValue?: Record<string, unknown>;
  secretsSet?: Record<string, boolean>;
  credentialStates?: Record<string, CredentialRefState>;
  context?: Record<string, unknown>;
  protocol?: string;
  submitLabel?: string;
  busy?: boolean;
  // Forwarded to fields with a route-sourced options list (optionsSource) and
  // to field probes.
  connectionId?: string;
  resource?: ResourceIdentity | null;
  record?: Row | null;
  probeTransport?: string;
  probeConnectionId?: string | null;
  adminOnlyLocked?: boolean;
}>();
const emit = defineEmits<{
  "update:modelValue": [value: Record<string, unknown>];
  "update:optionLabels": [labels: Record<string, string>];
  submit: [
    value: Record<string, unknown>,
    meta: { preserveCredentials: string[] },
  ];
}>();

const formEl = ref<HTMLFormElement | null>(null);
const values = reactive<Record<string, unknown>>({});
const errors = ref<Record<string, string>>({});
const touched = ref<Record<string, boolean>>({});
const submitted = ref(false);
const snapshot = ref("");
const checks = new Map<symbol, () => FieldError[]>();
const optionLabels: Record<string, string> = {};
const probeRequest = ref<{ key: string; at: number } | null>(null);

provideFormContext({
  id: useId(),
  submitted,
  adminOnlyLocked: toRef(() => Boolean(props.adminOnlyLocked)),
  probeRequest,
  errorFor: (path) => errors.value[path],
  clearError: (path) => {
    if (path in errors.value) {
      const next = { ...errors.value };
      delete next[path];
      errors.value = next;
    }
  },
  registerCheck: (key, check) => {
    checks.set(key, check);
    return () => checks.delete(key);
  },
  setOptionLabel: (path, label) => {
    if (optionLabels[path] === label) return;
    if (label === undefined) delete optionLabels[path];
    else optionLabels[path] = label;
    emit("update:optionLabels", { ...optionLabels });
  },
});

// A plugin may declare a config schema with no groups. Normalize so every
// consumer iterates safely.
const groups = computed(() => props.schema?.groups ?? []);
const allFields = computed(() => groups.value.flatMap((g) => g.fields ?? []));
const conditionValues = computed(() => ({
  ...values,
  ...(props.context ?? {}),
}));
const visibleGroups = computed(() =>
  groups.value
    .map((group) => ({ ...group, fields: visibleFields(group.fields ?? []) }))
    .filter((group) => group.fields.length > 0),
);
const errorCount = computed(() => Object.keys(errors.value).length);
const probeContext = computed<ProbeContext | undefined>(() => {
  if (!props.protocol) return undefined;
  const plain: Record<string, unknown> = {};
  const labels: Record<string, string> = {};
  for (const field of allFields.value) {
    labels[field.key] = field.label;
    if (
      !field.secret &&
      field.type !== "password" &&
      field.type !== "credential_ref"
    ) {
      plain[field.key] = values[field.key];
    }
  }
  return {
    protocol: props.protocol,
    values: plain,
    labels,
    transport: props.probeTransport,
    connectionId: props.probeConnectionId,
  };
});

function seed(): void {
  touched.value = {};
  errors.value = {};
  submitted.value = false;
  const next: Record<string, unknown> = {};
  for (const field of allFields.value) {
    const incoming = props.modelValue?.[field.key];
    next[field.key] = incoming !== undefined ? incoming : fieldDefault(field);
  }
  for (const key of Object.keys(values)) {
    if (!(key in next)) delete values[key];
  }
  Object.assign(values, next);
  snapshot.value = JSON.stringify(values);
  emit("update:modelValue", { ...values });
}

function modelMatchesValues(model?: Record<string, unknown>): boolean {
  for (const field of allFields.value) {
    // Composite values are objects/arrays/maps; re-seeding them on identity
    // would loop, so they don't drive the match check.
    if (
      field.type === "object" ||
      field.type === "array" ||
      field.type === "map"
    )
      continue;
    const incoming = model?.[field.key];
    const expected = incoming !== undefined ? incoming : fieldDefault(field);
    if (values[field.key] !== expected) return false;
  }
  return true;
}

function fieldDefault(field: Field): unknown {
  return defaultForField(field, {
    resource: props.resource,
    record: props.record,
  });
}

watch(() => props.schema, seed, { immediate: true });
watch(
  () => props.modelValue,
  (model) => {
    if (!modelMatchesValues(model)) seed();
  },
  { deep: true },
);

function set(field: Field, value: unknown): void {
  touched.value = { ...touched.value, [field.key]: true };
  values[field.key] = value;
  emit("update:modelValue", { ...values });
}

function visibleFields(fields: Field[]): Field[] {
  return fields.filter((f) => isVisible(f.visibleWhen, conditionValues.value));
}

// preserved reports a write-only value the backend keeps when left untouched:
// an already-set secret, or an unreadable configured credential.
function preserved(field: Field): "secret" | "credential" | null {
  const value = values[field.key];
  if (field.secret && props.secretsSet?.[field.key] && isEmpty(value)) {
    return "secret";
  }
  const state = props.credentialStates?.[field.key];
  if (
    field.type === "credential_ref" &&
    state?.state === "set" &&
    !state.readable &&
    !touched.value[field.key] &&
    isEmpty(value)
  ) {
    return "credential";
  }
  return null;
}

function setErrors(list: FieldError[]): void {
  const next: Record<string, string> = {};
  for (const e of list) next[e.path] ??= e.message;
  errors.value = next;
}

interface Validated {
  value: Record<string, unknown>;
  preserveCredentials: string[];
  valid: boolean;
}

function runValidation(): Validated {
  submitted.value = true;
  const preserveCredentials: string[] = [];
  const { value, errors: found } = collectSchema(
    allFields.value,
    values,
    props.context,
    (field) => {
      const kept = preserved(field);
      if (kept === "credential") preserveCredentials.push(field.key);
      return kept !== null;
    },
  );
  for (const check of checks.values()) found.push(...check());
  setErrors(found);
  return {
    value: value as Record<string, unknown>,
    preserveCredentials,
    valid: found.length === 0,
  };
}

// validate shows every field error without submitting, so a host form can
// report its own fields together with the schema's.
function validate(): boolean {
  return runValidation().valid;
}

function onSubmit(): void {
  const { value, preserveCredentials, valid } = runValidation();
  if (!valid) {
    void nextTick(() => focusFirstInvalid(formEl.value));
    return;
  }
  emit("submit", value, { preserveCredentials });
}

// showErrors places server-reported field errors on the matching controls.
function showErrors(list: FieldError[]): void {
  setErrors(list);
  void nextTick(() => focusFirstInvalid(formEl.value));
}

// runProbeFor starts the probe that fills the refused fields, when every
// refused field is one that only its probe fills and the user may run it.
// It reports whether it did; the caller then skips its error report, the
// probe's review being the next step.
function runProbeFor(list: FieldError[]): boolean {
  if (!list.length || !probeContext.value) return false;
  const fields = list.map((e) =>
    allFields.value.find((f) => f.key === e.field),
  );
  if (
    fields.some(
      (f) =>
        !f?.probe?.exclusive || (f.adminOnly && Boolean(props.adminOnlyLocked)),
    )
  ) {
    return false;
  }
  probeRequest.value = { key: fields[0]!.key, at: Date.now() };
  return true;
}

function isDirty(): boolean {
  return JSON.stringify(values) !== snapshot.value;
}

function markClean(): void {
  snapshot.value = JSON.stringify(values);
}

function onKeydown(event: KeyboardEvent): void {
  if (!isImplicitSubmit(event)) return;
  event.preventDefault();
  onSubmit();
}

function collect(): {
  value: Record<string, unknown>;
  preserveCredentials: string[];
} | null {
  const { value, preserveCredentials, valid } = runValidation();
  if (valid) return { value, preserveCredentials };
  void nextTick(() => focusFirstInvalid(formEl.value));
  return null;
}

defineExpose({
  submit: onSubmit,
  collect,
  validate,
  showErrors,
  runProbeFor,
  isDirty,
  markClean,
});
</script>

<template>
  <form
    ref="formEl"
    class="flex min-w-0 flex-col gap-6"
    novalidate
    @submit.prevent="onSubmit"
    @keydown="onKeydown"
  >
    <p
      v-if="submitted && errorCount"
      role="alert"
      class="rounded-md border border-rose-500/30 bg-rose-50 px-3 py-2 text-sm text-rose-800 dark:bg-rose-950/50 dark:text-rose-200"
    >
      {{
        errorCount === 1
          ? "Fix the highlighted field to continue."
          : `Fix the ${errorCount} highlighted fields to continue.`
      }}
    </p>
    <fieldset
      v-for="group in visibleGroups"
      :key="group.name"
      class="flex min-w-0 flex-col gap-4"
    >
      <legend
        class="mb-1 text-xs font-semibold tracking-wide text-surface-500 uppercase dark:text-surface-400"
      >
        {{ group.name }}
      </legend>
      <FormField
        v-for="field in group.fields"
        :key="field.key"
        :field="field"
        :model-value="values[field.key]"
        :secret-set="secretsSet?.[field.key]"
        :credential-state="credentialStates?.[field.key]"
        :protocol="protocol"
        :connection-id="connectionId"
        :resource="resource"
        :record="record"
        :probe="field.probe ? probeContext : undefined"
        @update:model-value="set(field, $event)"
      />
    </fieldset>

    <div v-if="submitLabel" class="flex justify-end">
      <Button
        type="submit"
        :label="submitLabel"
        :loading="busy"
        :disabled="busy"
        :aria-busy="busy ? true : undefined"
      />
    </div>
  </form>
</template>
