<script setup lang="ts">
import { computed, onUnmounted, ref, toRef, useId, watch } from "vue";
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
import type { AutoCompleteCompleteEvent } from "primevue/autocomplete";
import type {
  CredentialRefState,
  Field,
  ResourceIdentity,
  Row,
  ValidatorType as ValidatorTypeValue,
} from "@/types/projection";
import { FieldType, ValidatorType } from "@/types/projection";
import AppIcon from "@/components/AppIcon.vue";
import { fieldError, fieldHelp, fieldLabel } from "@/primevue/preset";
import CredentialSelect from "./CredentialSelect.vue";
import CodeTextEditor from "../shared/CodeTextEditor.vue";
import ObjectField from "./ObjectField.vue";
import ArrayField from "./ArrayField.vue";
import MapField from "./MapField.vue";
import { claimEscape } from "@/primevue/overlayEscape";
import FieldProbe from "./FieldProbe.vue";
import { controlIdFor, useFormContext, type ProbeContext } from "./formContext";
import { OPTION_PAGE_LIMIT, useFieldOptions } from "./useFieldOptions";

const props = defineProps<{
  field: Field;
  modelValue: unknown;
  path?: string;
  error?: string | null;
  secretSet?: boolean;
  credentialState?: CredentialRefState;
  protocol?: string;
  connectionId?: string;
  resource?: ResourceIdentity | null;
  record?: Row | null;
  // hideLabel keeps the label for assistive tech only; compact also moves
  // help out of view, for a field drawn as a table cell.
  hideLabel?: boolean;
  compact?: boolean;
  // labelContext extends the label where the visible one is a shared header,
  // e.g. "Nullable, column 2"; only used with a visually hidden label.
  labelContext?: string;
  probe?: ProbeContext;
}>();
const emit = defineEmits<{ "update:modelValue": [value: unknown] }>();

const form = useFormContext();
const localId = useId();
const fieldPath = computed(() => props.path ?? props.field.key);
const controlId = computed(() =>
  controlIdFor(form?.id ?? localId, fieldPath.value),
);
const labelId = computed(() => `${controlId.value}-label`);
const helpId = computed(() => `${controlId.value}-help`);
const errorId = computed(() => `${controlId.value}-error`);
const shownError = computed(
  () => props.error ?? form?.errorFor(fieldPath.value) ?? null,
);
const describedBy = computed(
  () =>
    [
      props.field.help ? helpId.value : "",
      shownError.value ? errorId.value : "",
    ]
      .filter(Boolean)
      .join(" ") || undefined,
);
const ariaInvalid = computed(() => (shownError.value ? true : undefined));
const ariaRequired = computed(() => (props.field.required ? true : undefined));
const a11y = computed(() => ({
  "aria-invalid": ariaInvalid.value,
  "aria-describedby": describedBy.value,
  "aria-required": ariaRequired.value,
}));
const isComposite = computed(
  () =>
    props.field.type === FieldType.Object ||
    props.field.type === FieldType.Array ||
    props.field.type === FieldType.Map,
);

const {
  options,
  truncated: optionsTruncated,
  loading: optionsLoading,
  scroller: optionScroller,
  search: searchOptions,
} = useFieldOptions({
  field: toRef(props, "field"),
  connectionId: toRef(props, "connectionId"),
  resource: toRef(props, "resource"),
  record: toRef(props, "record"),
});

const optionLabel = computed(() => {
  const value = props.modelValue;
  if (value === null || value === undefined || value === "") return undefined;
  return options.value.find((o) => String(o.value) === String(value))?.label;
});
watch(optionLabel, (label) => form?.setOptionLabel(fieldPath.value, label), {
  immediate: true,
});
onUnmounted(() => form?.setOptionLabel(fieldPath.value, undefined));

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

const TEXT_INPUT_TYPES: Partial<Record<Field["type"], string>> = {
  [FieldType.Email]: "email",
  [FieldType.Url]: "url",
  [FieldType.Tel]: "tel",
};
const inputType = computed(() => TEXT_INPUT_TYPES[props.field.type] ?? "text");

function update(value: unknown): void {
  form?.clearError(fieldPath.value);
  emit("update:modelValue", value);
}

// A number field commits on every keystroke (input) and again on blur
// (update:modelValue); the second commit of the same value is dropped.
let lastNumber: number | null | undefined;
watch(
  () => props.modelValue,
  (v) => {
    lastNumber = typeof v === "number" ? v : null;
  },
);
function commitNumber(value: unknown): void {
  const n = typeof value === "number" ? value : null;
  if (n === lastNumber) return;
  lastNumber = n;
  update(n);
}

const suggestions = ref<string[]>([]);
function suggestionLabel(value: string): string {
  const label = options.value.find((o) => String(o.value) === value)?.label;
  return label && label !== value ? label : "";
}
// PrimeVue debounces the search, so a keystroke made just before the list was
// dismissed (Escape, a click elsewhere) would reopen it. Only typing after the
// dismissal, or the dropdown button, opens it again. PrimeVue has no API to
// cancel that pending search, so Escape clears its timer on the instance, and a
// search that still arrives for the dismissed text ends without opening.
// PrimeVue keeps the timer's reference after it fires or is cleared, so it is
// dropped here at both points: a set searchTimeout means a search is pending.
interface PendingSearch {
  searchTimeout?: ReturnType<typeof setTimeout> | null;
  searching?: boolean;
}
const autoComplete = ref<PendingSearch | null>(null);
let dismissedQuery: string | null = null;
// PrimeVue schedules a search for blank text too but never completes it, so
// a blank query has nothing pending for Escape to cancel.
let blankQuery = true;
function onSuggestionsClosed(): void {
  dismissedQuery = String(props.modelValue ?? "");
}
// An Escape that cancels a pending search was meant for the suggestions, so it
// does not also close the surrounding dialog.
function onSuggestionsEscape(event: KeyboardEvent): void {
  onSuggestionsClosed();
  const ac = autoComplete.value;
  if (ac?.searchTimeout) {
    clearTimeout(ac.searchTimeout);
    ac.searchTimeout = null;
    if (!blankQuery) claimEscape(event);
  }
}
function onTyped(value: unknown): void {
  // PrimeVue cleared its timer before this update and schedules a new one
  // right after it, unless the text is now empty.
  if (autoComplete.value) autoComplete.value.searchTimeout = null;
  dismissedQuery = null;
  blankQuery = String(value ?? "").trim() === "";
  update(value);
}
function onComplete(event: AutoCompleteCompleteEvent): void {
  if (autoComplete.value) autoComplete.value.searchTimeout = null;
  const fromDropdown = event.originalEvent?.type === "click";
  if (!fromDropdown && event.query === dismissedQuery) {
    if (autoComplete.value) autoComplete.value.searching = false;
    return;
  }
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
  <div
    class="flex min-w-0 flex-col gap-1.5"
    :data-field-path="fieldPath"
    :data-invalid="shownError ? 'true' : undefined"
  >
    <label
      :id="labelId"
      :for="isComposite ? undefined : controlId"
      :class="hideLabel || compact ? 'sr-only' : fieldLabel"
    >
      {{ labelContext ? `${field.label}, ${labelContext}` : field.label }}
      <span v-if="field.required" class="text-rose-500" aria-hidden="true"
        >*</span
      >
    </label>

    <CredentialSelect
      v-if="field.type === FieldType.CredentialRef && field.credential"
      :selector="field.credential"
      :protocol="protocol"
      :model-value="(modelValue as string) ?? ''"
      :state="credentialState"
      :input-id="controlId"
      :labelled-by="labelId"
      :invalid="Boolean(shownError)"
      :described-by="describedBy"
      @update:model-value="update"
    />

    <div
      v-else-if="field.secret && !showSecretValue"
      class="flex items-center justify-between gap-3 rounded-md border border-surface-300 px-3 py-1.5 text-sm dark:border-surface-700"
    >
      <span
        class="flex min-w-0 items-center gap-2 text-surface-600 dark:text-surface-300"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'lock' }" :size="14" />
        <span class="truncate">Set · hidden</span>
      </span>
      <Button
        :id="controlId"
        type="button"
        size="small"
        variant="text"
        label="Replace"
        :aria-label="`Replace ${field.label}`"
        @click="startReplace"
      />
    </div>

    <Select
      v-else-if="field.type === FieldType.Select"
      :input-id="controlId"
      :model-value="modelValue"
      :options="options"
      option-label="label"
      option-value="value"
      :filter="optionsTruncated || options.length > 8"
      :loading="optionsLoading"
      :virtual-scroller-options="optionScroller"
      :placeholder="field.placeholder ?? 'Select…'"
      :invalid="Boolean(shownError)"
      :aria-labelledby="labelId"
      :aria-describedby="describedBy"
      @filter="searchOptions(String($event.value ?? ''))"
      @update:model-value="update"
    >
      <template v-if="optionsTruncated" #footer>
        <p class="px-3 py-2 text-xs text-muted-color">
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
      :loading="optionsLoading"
      :virtual-scroller-options="optionScroller"
      :max-selected-labels="3"
      :placeholder="field.placeholder ?? 'Select…'"
      :invalid="Boolean(shownError)"
      :aria-labelledby="labelId"
      :aria-describedby="describedBy"
      @filter="searchOptions(String($event.value ?? ''))"
      @update:model-value="update"
    >
      <template v-if="optionsTruncated" #footer>
        <p class="px-3 py-2 text-xs text-muted-color">
          Showing first {{ OPTION_PAGE_LIMIT }} — type to search
        </p>
      </template>
    </MultiSelect>

    <ToggleSwitch
      v-else-if="field.type === FieldType.Toggle"
      :input-id="controlId"
      :model-value="Boolean(modelValue)"
      :invalid="Boolean(shownError)"
      :pt="{ input: { 'aria-describedby': describedBy } }"
      @update:model-value="update"
    />

    <FileUpload
      v-else-if="field.type === FieldType.File"
      mode="basic"
      custom-upload
      :multiple="true"
      :choose-label="field.placeholder ?? 'Choose file'"
      :pt="{
        root: { 'aria-labelledby': labelId, 'aria-describedby': describedBy },
      }"
      :invalid="Boolean(shownError)"
      @select="updateFiles"
    />

    <div
      v-else-if="field.type === FieldType.Json"
      class="h-56 overflow-hidden rounded-md border border-surface-300 dark:border-surface-700"
      :class="shownError ? 'border-rose-500 dark:border-rose-500' : ''"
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
      :invalid="Boolean(shownError)"
      v-bind="a11y"
      @update:model-value="update"
    />

    <Password
      v-else-if="field.type === FieldType.Password"
      :input-id="controlId"
      :model-value="(modelValue as string) ?? ''"
      :feedback="false"
      toggle-mask
      :invalid="Boolean(shownError)"
      :input-props="{
        autocomplete: 'new-password',
        'aria-expanded': undefined,
        'aria-haspopup': undefined,
        ...a11y,
      }"
      @update:model-value="update"
    />

    <InputText
      v-else-if="field.type === FieldType.Decimal"
      :id="controlId"
      :model-value="modelValue == null ? '' : String(modelValue)"
      inputmode="decimal"
      autocomplete="off"
      spellcheck="false"
      class="font-mono"
      :placeholder="field.placeholder"
      :invalid="Boolean(shownError)"
      v-bind="a11y"
      @update:model-value="update($event?.trim() ?? '')"
    />

    <InputNumber
      v-else-if="field.type === FieldType.Number"
      :input-id="controlId"
      :model-value="(modelValue as number) ?? null"
      :use-grouping="false"
      :min="min"
      :max="max"
      :step="step"
      :invalid="Boolean(shownError)"
      :pt="{ pcInputText: { root: a11y } }"
      :pt-options="{ mergeProps: true }"
      @input="commitNumber($event.value)"
      @update:model-value="commitNumber"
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
      :invalid="Boolean(shownError)"
      :pt="{ pcInputText: { root: a11y } }"
      :pt-options="{ mergeProps: true }"
      @input="commitNumber($event.value)"
      @update:model-value="commitNumber"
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
        :aria-labelledby="labelId"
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

    <div
      v-else-if="field.type === FieldType.Radio"
      role="radiogroup"
      class="flex min-w-0 flex-col gap-2 pt-1"
      :aria-labelledby="labelId"
      :aria-invalid="ariaInvalid"
      :aria-describedby="describedBy"
    >
      <label
        v-for="(opt, i) in options"
        :key="String(opt.value)"
        class="flex items-center gap-2 text-sm text-surface-700 dark:text-surface-200"
      >
        <RadioButton
          :model-value="modelValue"
          :value="opt.value"
          :input-id="`${controlId}-${i}`"
          @update:model-value="update"
        />
        <span class="min-w-0 wrap-break-word">{{ opt.label }}</span>
      </label>
    </div>

    <AutoComplete
      v-else-if="field.type === FieldType.AutoComplete"
      ref="autoComplete"
      :input-id="controlId"
      :model-value="(modelValue as string) ?? ''"
      :suggestions="suggestions"
      dropdown
      :placeholder="field.placeholder"
      :invalid="Boolean(shownError)"
      :aria-labelledby="labelId"
      :aria-describedby="describedBy"
      @complete="onComplete"
      @before-hide="onSuggestionsClosed"
      @keydown.escape="onSuggestionsEscape"
      @update:model-value="onTyped"
    >
      <template #option="{ option }">
        <span class="flex min-w-0 items-baseline justify-between gap-3">
          <span class="truncate">{{ option }}</span>
          <span
            v-if="suggestionLabel(option)"
            class="truncate text-xs text-muted-color"
          >
            {{ suggestionLabel(option) }}
          </span>
        </span>
      </template>
    </AutoComplete>

    <ObjectField
      v-else-if="field.type === FieldType.Object"
      :field="field"
      :path="fieldPath"
      :model-value="modelValue"
      :connection-id="connectionId"
      :resource="resource"
      :record="record"
      :labelled-by="labelId"
      @update:model-value="update"
    />

    <ArrayField
      v-else-if="field.type === FieldType.Array"
      :field="field"
      :path="fieldPath"
      :model-value="modelValue"
      :connection-id="connectionId"
      :resource="resource"
      :record="record"
      :labelled-by="labelId"
      @update:model-value="update"
    />

    <MapField
      v-else-if="field.type === FieldType.Map"
      :field="field"
      :path="fieldPath"
      :model-value="modelValue"
      :connection-id="connectionId"
      :resource="resource"
      :record="record"
      :labelled-by="labelId"
      @update:model-value="update"
    />

    <InputText
      v-else-if="field.type === FieldType.Duration"
      :id="controlId"
      :model-value="(modelValue as string) ?? ''"
      :placeholder="field.placeholder ?? '30s, 5m, 1h'"
      :invalid="Boolean(shownError)"
      v-bind="a11y"
      @update:model-value="update"
    />

    <InputText
      v-else
      :id="controlId"
      :type="inputType"
      :model-value="(modelValue as string) ?? ''"
      :placeholder="field.placeholder"
      :invalid="Boolean(shownError)"
      v-bind="a11y"
      @update:model-value="update"
    />

    <FieldProbe
      v-if="field.probe && probe"
      :field="field"
      :context="probe"
      @apply="update"
    />

    <p v-if="field.help" :id="helpId" :class="compact ? 'sr-only' : fieldHelp">
      {{ field.help }}
    </p>
    <p v-if="shownError" :id="errorId" :class="fieldError">
      <AppIcon
        :icon="{ type: 'lucide', value: 'circle-alert' }"
        :size="13"
        class="mt-px shrink-0"
      />
      <span>{{ shownError }}</span>
    </p>
  </div>
</template>
