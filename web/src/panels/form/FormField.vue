<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from "vue";
import InputText from "primevue/inputtext";
import InputNumber from "primevue/inputnumber";
import Slider from "primevue/slider";
import RadioButton from "primevue/radiobutton";
import Password from "primevue/password";
import Textarea from "primevue/textarea";
import Select from "primevue/select";
import MultiSelect from "primevue/multiselect";
import AutoComplete from "primevue/autocomplete";
import ToggleSwitch from "primevue/toggleswitch";
import Button from "primevue/button";
import FileUpload from "primevue/fileupload";
import type { FileUploadSelectEvent } from "primevue/fileupload";
import type {
  CredentialRefState,
  Field,
  Option,
  ResourceIdentity,
  Row,
  ValidatorType as ValidatorTypeValue,
} from "@/types/projection";
import { FieldType, ValidatorType } from "@/types/projection";
import { fetchPage } from "@/api/dataSource";
import AppIcon from "@/components/AppIcon.vue";
import CredentialSelect from "./CredentialSelect.vue";
import CodeTextEditor from "../shared/CodeTextEditor.vue";
import ObjectField from "./ObjectField.vue";
import ArrayField from "./ArrayField.vue";
import MapField from "./MapField.vue";

const props = defineProps<{
  field: Field;
  modelValue: unknown;
  error?: string | null;
  secretSet?: boolean;
  credentialState?: CredentialRefState;
  protocol?: string;
  connectionId?: string;
  resource?: ResourceIdentity | null;
  record?: Row | null;
  hideLabel?: boolean;
  idPrefix?: string;
}>();
const emit = defineEmits<{ "update:modelValue": [value: unknown] }>();

// A route-sourced option set is bounded to one page; once truncated the control
// stops pretending the list is complete and searches the server instead.
const OPTION_PAGE_LIMIT = 500;
const SEARCH_DEBOUNCE_MS = 250;
const VIRTUAL_THRESHOLD = 100;
const OPTION_HEIGHT = 32;

const fetchedOptions = ref<Option[] | null>(null);
const optionsTruncated = ref(false);
const options = computed<Option[]>(
  () => fetchedOptions.value ?? props.field.options ?? [],
);
const optionScroller = computed(() =>
  options.value.length > VIRTUAL_THRESHOLD
    ? { itemSize: OPTION_HEIGHT }
    : undefined,
);
let optionsRequest = 0;
let searchHandle: ReturnType<typeof setTimeout> | undefined;

function rowOption(row: Row): Option {
  const r = row as Record<string, unknown>;
  const raw = r.value ?? r.name ?? r.column_name ?? r.column ?? r.key ?? "";
  const value =
    typeof raw === "number" || typeof raw === "boolean" ? raw : String(raw);
  return { value, label: String(r.label ?? r.name ?? value) };
}

async function loadOptions(query = ""): Promise<void> {
  const src = props.field.optionsSource;
  if (!src || !props.connectionId) return;
  const request = ++optionsRequest;
  try {
    const page = await fetchPage<Row>(
      props.connectionId,
      src,
      { resource: props.resource ?? null, record: props.record ?? null },
      {
        limit: OPTION_PAGE_LIMIT,
        filter: query ? { q: query } : undefined,
      },
    );
    if (request !== optionsRequest) return;
    fetchedOptions.value = page.items.map(rowOption);
    if (!query) optionsTruncated.value = Boolean(page.nextCursor);
  } catch {
    if (request !== optionsRequest) return;
    fetchedOptions.value = [];
  }
}

// Only a truncated option set needs the server; a complete one is already
// loaded and PrimeVue's own filter handles it without a round trip.
function searchOptions(query: string): void {
  if (!optionsTruncated.value) return;
  if (searchHandle) clearTimeout(searchHandle);
  searchHandle = setTimeout(
    () => void loadOptions(query.trim()),
    SEARCH_DEBOUNCE_MS,
  );
}

watch(
  () => [
    props.field.optionsSource,
    props.connectionId,
    props.resource?.uid,
    props.record,
  ],
  () => {
    optionsTruncated.value = false;
    void loadOptions();
  },
  { immediate: true },
);

onUnmounted(() => {
  if (searchHandle) clearTimeout(searchHandle);
});

const editingSecret = ref(false);
const showSecretValue = computed(
  () => !props.field.secret || !props.secretSet || editingSecret.value,
);

function bound(type: ValidatorTypeValue): number | undefined {
  const v = props.field.validators?.find((x) => x.type === type);
  const n = v === undefined ? NaN : Number(v.value);
  return Number.isFinite(n) ? n : undefined;
}
const min = computed(() => bound(ValidatorType.Min));
const max = computed(() => bound(ValidatorType.Max));
const step = computed(() => props.field.step ?? 1);
const sliderValue = computed(() =>
  typeof props.modelValue === "number" ? props.modelValue : (min.value ?? 0),
);
// Nested fields extend their parent's id so a repeated key (a column "name"
// inside a table form that also has a "name") never shares an id or label.
const controlId = computed(
  () => `${props.idPrefix ?? "field"}-${props.field.key}`,
);
const errorId = computed(() => `${controlId.value}-error`);
const describedBy = computed(() => (props.error ? errorId.value : undefined));
const ariaInvalid = computed(() => (props.error ? true : undefined));

const TEXT_INPUT_TYPES: Partial<Record<Field["type"], string>> = {
  [FieldType.Email]: "email",
  [FieldType.Url]: "url",
  [FieldType.Tel]: "tel",
};
const inputType = computed(() => TEXT_INPUT_TYPES[props.field.type] ?? "text");

function update(value: unknown): void {
  emit("update:modelValue", value);
}

const suggestions = ref<string[]>([]);
function onComplete(event: { query: string }): void {
  const all = options.value.map((o) => String(o.value));
  const q = event.query.trim().toLowerCase();
  suggestions.value = q ? all.filter((s) => s.toLowerCase().includes(q)) : all;
}

const jsonText = computed(() => {
  const v = props.modelValue;
  if (v === undefined || v === null) return "";
  if (typeof v === "string") return v;
  try {
    return JSON.stringify(v, null, 2);
  } catch {
    return String(v);
  }
});

function startReplace(): void {
  editingSecret.value = true;
  update("");
}

function updateFiles(event: FileUploadSelectEvent): void {
  const files = Array.isArray(event.files) ? event.files : [event.files];
  update(files.filter((file): file is File => file instanceof File));
}
</script>

<template>
  <div class="flex min-w-0 flex-col gap-1">
    <label
      v-if="!hideLabel"
      :for="controlId"
      class="text-sm font-medium wrap-break-word text-surface-700 dark:text-surface-200"
    >
      {{ field.label }}
      <span v-if="field.required" class="text-red-500">*</span>
    </label>

    <CredentialSelect
      v-if="field.type === FieldType.CredentialRef && field.credential"
      :selector="field.credential"
      :protocol="protocol"
      :model-value="(modelValue as string) ?? ''"
      :state="credentialState"
      @update:model-value="update"
    />

    <Button
      v-else-if="field.secret && !showSecretValue"
      type="button"
      :pt="{
        root: 'flex w-full items-center justify-between rounded-md border border-surface-300 px-2.5 py-1.5 text-sm text-surface-500 dark:border-surface-700',
      }"
      @click="startReplace"
    >
      <span>•••••••• Set</span>
      <span class="text-xs text-primary-500">Replace</span>
    </Button>

    <Select
      v-else-if="field.type === FieldType.Select"
      :input-id="controlId"
      :model-value="modelValue"
      :options="options"
      option-label="label"
      option-value="value"
      :filter="optionsTruncated"
      :virtual-scroller-options="optionScroller"
      :placeholder="field.placeholder ?? 'Select…'"
      :aria-invalid="ariaInvalid"
      :aria-describedby="describedBy"
      @filter="searchOptions(String($event.value ?? ''))"
      @update:model-value="update"
    >
      <template v-if="optionsTruncated" #footer>
        <p class="px-3 py-2 text-xs text-surface-400">
          Showing first {{ OPTION_PAGE_LIMIT }} — type to search
        </p>
      </template>
    </Select>

    <MultiSelect
      v-else-if="field.type === FieldType.MultiSelect"
      :input-id="controlId"
      :model-value="(modelValue as unknown[]) ?? []"
      :options="options"
      option-label="label"
      option-value="value"
      display="chip"
      filter
      :virtual-scroller-options="optionScroller"
      :max-selected-labels="3"
      :placeholder="field.placeholder ?? 'Select…'"
      :aria-invalid="ariaInvalid"
      :aria-describedby="describedBy"
      @filter="searchOptions(String($event.value ?? ''))"
      @update:model-value="update"
    >
      <template v-if="optionsTruncated" #footer>
        <p class="px-3 py-2 text-xs text-surface-400">
          Showing first {{ OPTION_PAGE_LIMIT }} — type to search
        </p>
      </template>
    </MultiSelect>

    <ToggleSwitch
      v-else-if="field.type === FieldType.Toggle"
      :input-id="controlId"
      :model-value="Boolean(modelValue)"
      :invalid="Boolean(error)"
      :pt="{ input: { 'aria-describedby': describedBy } }"
      @update:model-value="update"
    />

    <FileUpload
      v-else-if="field.type === FieldType.File"
      mode="basic"
      custom-upload
      :multiple="true"
      :choose-label="field.placeholder ?? 'Choose file'"
      :pt="{ root: { 'aria-label': field.label } }"
      :invalid="Boolean(error)"
      @select="updateFiles"
    />

    <div
      v-else-if="field.type === FieldType.Json"
      class="h-56 overflow-hidden rounded-md border border-surface-300 dark:border-surface-700"
    >
      <CodeTextEditor
        :value="jsonText"
        language="json"
        :aria-label="field.label"
        @update:value="update"
      />
    </div>

    <Textarea
      v-else-if="field.type === FieldType.Textarea"
      :id="controlId"
      :model-value="(modelValue as string) ?? ''"
      rows="4"
      :placeholder="field.placeholder"
      :aria-invalid="ariaInvalid"
      :aria-describedby="describedBy"
      @update:model-value="update"
    />

    <Password
      v-else-if="field.type === FieldType.Password"
      :input-id="controlId"
      :model-value="(modelValue as string) ?? ''"
      :feedback="false"
      toggle-mask
      :input-props="{
        autocomplete: 'new-password',
        'aria-expanded': undefined,
        'aria-haspopup': undefined,
        'aria-invalid': ariaInvalid,
        'aria-describedby': describedBy,
      }"
      @update:model-value="update"
    />

    <InputNumber
      v-else-if="field.type === FieldType.Number"
      :input-id="controlId"
      :model-value="(modelValue as number) ?? null"
      :use-grouping="false"
      :min="min"
      :max="max"
      :step="step"
      :input-props="{
        'aria-invalid': ariaInvalid,
        'aria-describedby': describedBy,
      }"
      @update:model-value="update"
    />

    <InputNumber
      v-else-if="field.type === FieldType.Stepper"
      :input-id="controlId"
      :model-value="(modelValue as number) ?? null"
      :use-grouping="false"
      show-buttons
      button-layout="horizontal"
      :min="min"
      :max="max"
      :step="step"
      :input-props="{
        'aria-invalid': ariaInvalid,
        'aria-describedby': describedBy,
      }"
      @update:model-value="update"
    >
      <template #incrementicon>
        <AppIcon :icon="{ type: 'lucide', value: 'plus' }" :size="14" />
      </template>
      <template #decrementicon>
        <AppIcon :icon="{ type: 'lucide', value: 'minus' }" :size="14" />
      </template>
    </InputNumber>

    <div
      v-else-if="field.type === FieldType.Slider"
      class="flex items-center gap-3"
    >
      <Slider
        :model-value="sliderValue"
        :min="min ?? 0"
        :max="max ?? 100"
        :step="step"
        class="min-w-0 flex-1"
        :aria-label="field.label"
        :aria-invalid="ariaInvalid"
        :aria-describedby="describedBy"
        @update:model-value="update"
      />
      <span
        class="w-12 shrink-0 text-right text-sm text-surface-700 tabular-nums dark:text-surface-200"
        aria-live="polite"
        >{{ sliderValue }}</span
      >
    </div>

    <fieldset
      v-else-if="field.type === FieldType.Radio"
      class="flex min-w-0 flex-col gap-2 pt-1"
      :aria-invalid="ariaInvalid"
      :aria-describedby="describedBy"
    >
      <legend class="sr-only">{{ field.label }}</legend>
      <label
        v-for="opt in options"
        :key="String(opt.value)"
        class="flex items-center gap-2 text-sm text-surface-700 dark:text-surface-200"
      >
        <RadioButton
          :model-value="modelValue"
          :value="opt.value"
          :input-id="`${field.key}-${opt.value}`"
          @update:model-value="update"
        />
        <span class="min-w-0 wrap-break-word">{{ opt.label }}</span>
      </label>
    </fieldset>

    <AutoComplete
      v-else-if="field.type === FieldType.AutoComplete"
      :input-id="controlId"
      :model-value="(modelValue as string) ?? ''"
      :suggestions="suggestions"
      dropdown
      :placeholder="field.placeholder"
      :aria-invalid="ariaInvalid"
      :aria-describedby="describedBy"
      @complete="onComplete"
      @update:model-value="update"
    />

    <ObjectField
      v-else-if="field.type === FieldType.Object"
      :field="field"
      :id-prefix="controlId"
      :model-value="modelValue"
      :connection-id="connectionId"
      :resource="resource"
      :record="record"
      @update:model-value="update"
    />

    <ArrayField
      v-else-if="field.type === FieldType.Array"
      :field="field"
      :id-prefix="controlId"
      :model-value="modelValue"
      :connection-id="connectionId"
      :resource="resource"
      :record="record"
      @update:model-value="update"
    />

    <MapField
      v-else-if="field.type === FieldType.Map"
      :field="field"
      :id-prefix="controlId"
      :model-value="modelValue"
      :connection-id="connectionId"
      :resource="resource"
      :record="record"
      @update:model-value="update"
    />

    <InputText
      v-else-if="field.type === FieldType.Duration"
      :id="controlId"
      :model-value="(modelValue as string) ?? ''"
      :placeholder="field.placeholder ?? '30s, 5m, 1h'"
      :aria-invalid="ariaInvalid"
      :aria-describedby="describedBy"
      @update:model-value="update"
    />

    <InputText
      v-else
      :id="controlId"
      :type="inputType"
      :model-value="(modelValue as string) ?? ''"
      :placeholder="field.placeholder"
      :aria-invalid="ariaInvalid"
      :aria-describedby="describedBy"
      @update:model-value="update"
    />

    <p
      v-if="field.help"
      class="text-xs wrap-break-word text-surface-500 dark:text-surface-400"
    >
      {{ field.help }}
    </p>
    <p
      v-if="error"
      :id="errorId"
      role="alert"
      class="text-xs wrap-break-word text-red-500"
    >
      {{ error }}
    </p>
  </div>
</template>
