<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from "vue";
import Button from "primevue/button";
import InputText from "primevue/inputtext";
import type {
  Field,
  ResourceIdentity,
  Row as ProjectionRow,
} from "@/types/projection";
import FormField from "./FormField.vue";
import AppIcon from "@/components/AppIcon.vue";
import { fieldError } from "@/primevue/preset";
import { defaultForField } from "./defaults";
import { isEmpty } from "./condition";
import { controlIdFor, entryPath, useFormContext } from "./formContext";
import type { FieldError } from "./collect";

const props = defineProps<{
  field: Field;
  modelValue: unknown;
  path: string;
  connectionId?: string;
  resource?: ResourceIdentity | null;
  record?: ProjectionRow | null;
  labelledBy?: string;
}>();
const emit = defineEmits<{
  "update:modelValue": [value: Record<string, unknown>];
}>();

interface Row {
  id: number;
  key: string;
  value: unknown;
}

const form = useFormContext();
let seq = 0;

function toRows(obj: unknown): Row[] {
  return Object.entries((obj ?? {}) as Record<string, unknown>).map(
    ([key, value]) => ({ id: ++seq, key, value }),
  );
}
function toObject(list: Row[]): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const r of list) if (r.key.trim() !== "") out[r.key] = r.value;
  return out;
}
function canon(obj: Record<string, unknown>): string {
  return JSON.stringify(
    Object.entries(obj).sort(([a], [b]) => (a < b ? -1 : 1)),
  );
}

// Rows stay the source of truth while editing, so a blank or repeated key is
// reported on its row instead of silently dropping or overwriting an entry.
const rows = ref<Row[]>(toRows(props.modelValue));

watch(
  () => props.modelValue,
  (v) => {
    if (
      canon((v ?? {}) as Record<string, unknown>) !==
      canon(toObject(rows.value))
    )
      rows.value = toRows(v);
  },
);

const keyErrors = computed<Record<number, string>>(() => {
  const out: Record<number, string> = {};
  const seen = new Map<string, number>();
  for (const row of rows.value) {
    const key = row.key.trim();
    if (key === "") {
      if (form?.submitted.value && !isEmpty(row.value)) {
        out[row.id] = "Enter a key.";
      }
      continue;
    }
    if (seen.has(key)) {
      out[row.id] = `Duplicate key "${key}".`;
      out[seen.get(key) as number] ??= `Duplicate key "${key}".`;
    } else {
      seen.set(key, row.id);
    }
  }
  return out;
});

function rowChecks(): FieldError[] {
  const label = props.field.keyLabel ?? "Key";
  const out: FieldError[] = [];
  const seen = new Set<string>();
  for (const row of rows.value) {
    const key = row.key.trim();
    if (key === "" && !isEmpty(row.value)) {
      out.push({
        field: props.path,
        path: props.path,
        message: `${label} is required for every entry.`,
      });
    } else if (key !== "" && seen.has(key)) {
      out.push({
        field: props.path,
        path: props.path,
        message: `Duplicate ${label.toLowerCase()} "${key}".`,
      });
    }
    seen.add(key);
  }
  return out;
}

const unregister = form?.registerCheck(Symbol(props.path), rowChecks);
onBeforeUnmount(() => unregister?.());

function keyId(row: Row): string {
  return controlIdFor(form?.id ?? "map", `${props.path}#${row.id}`);
}

function emitRows(): void {
  form?.clearError(props.path);
  emit("update:modelValue", toObject(rows.value));
}
function setKey(index: number, key: string): void {
  rows.value[index] = { ...rows.value[index], key };
  emitRows();
}
function setValue(index: number, value: unknown): void {
  rows.value[index] = { ...rows.value[index], value };
  emitRows();
}
function add(): void {
  rows.value = [
    ...rows.value,
    {
      id: ++seq,
      key: "",
      value: props.field.item
        ? defaultForField(props.field.item, {
            resource: props.resource,
            record: props.record,
          })
        : "",
    },
  ];
}
function removeAt(index: number): void {
  rows.value = rows.value.filter((_, i) => i !== index);
  emitRows();
}
</script>

<template>
  <div
    role="group"
    :aria-labelledby="labelledBy"
    class="@container flex min-w-0 flex-col gap-2"
  >
    <p v-if="!rows.length" class="text-xs text-surface-500">No entries yet.</p>

    <div
      v-for="(row, index) in rows"
      :key="row.id"
      class="flex min-w-0 flex-col gap-2 @sm:flex-row @sm:items-start"
    >
      <div class="flex min-w-0 flex-col gap-1 @sm:basis-1/3">
        <InputText
          :id="keyId(row)"
          :model-value="row.key"
          :placeholder="field.keyPlaceholder ?? field.keyLabel ?? 'Key'"
          :aria-label="`${field.keyLabel ?? 'Key'} ${index + 1}`"
          :invalid="Boolean(keyErrors[row.id])"
          :aria-describedby="
            keyErrors[row.id] ? `${keyId(row)}-error` : undefined
          "
          @update:model-value="setKey(index, $event ?? '')"
        />
        <p
          v-if="keyErrors[row.id]"
          :id="`${keyId(row)}-error`"
          :class="fieldError"
        >
          {{ keyErrors[row.id] }}
        </p>
      </div>
      <div
        class="min-w-0 flex-1"
        role="group"
        :aria-label="`Value ${index + 1}`"
      >
        <FormField
          v-if="field.item"
          :field="field.item"
          :path="entryPath(path, row.key)"
          :model-value="row.value"
          :connection-id="connectionId"
          :resource="resource"
          :record="record"
          hide-label
          @update:model-value="(value) => setValue(index, value)"
        />
      </div>
      <Button
        type="button"
        severity="danger"
        variant="text"
        class="shrink-0 self-end @sm:self-auto"
        :aria-label="`Remove entry ${index + 1}`"
        @click="removeAt(index)"
      >
        <template #icon>
          <AppIcon :icon="{ type: 'lucide', value: 'trash-2' }" :size="15" />
        </template>
      </Button>
    </div>

    <div>
      <Button
        type="button"
        severity="secondary"
        size="small"
        class="max-w-full whitespace-normal!"
        :label="field.addLabel ?? 'Add entry'"
        @click="add"
      >
        <template #icon>
          <AppIcon :icon="{ type: 'lucide', value: 'plus' }" :size="14" />
        </template>
      </Button>
    </div>
  </div>
</template>
