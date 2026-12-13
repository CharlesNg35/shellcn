<script setup lang="ts">
import { computed, nextTick, ref, watch } from "vue";
import DatePicker from "primevue/datepicker";
import Select from "primevue/select";
import { formatLogTime } from "./logFormat";

const props = defineProps<{
  showSince: boolean;
  showTail: boolean;
  // The viewer keeps at most this many lines, whatever the server sends.
  keep: number;
}>();
const since = defineModel<string>("since", { required: true });
const tail = defineModel<string>("tail", { required: true });
const emit = defineEmits<{ change: [] }>();

const CUSTOM = "custom";
const PRESETS = [
  { label: "All time", value: "all" },
  { label: "Last 5 min", value: "5m" },
  { label: "Last 15 min", value: "15m" },
  { label: "Last hour", value: "1h" },
  { label: "Last 6 hours", value: "6h" },
  { label: "Last 24 hours", value: "24h" },
  { label: "Last 7 days", value: "168h" },
];

function isAbsolute(value: string): boolean {
  return !Number.isNaN(Date.parse(value)) && /^\d{4}-/.test(value);
}

// A picked start time is sent as RFC 3339, which every log source accepts as
// well as a duration.
const customAt = ref<Date | null>(
  isAbsolute(since.value) ? new Date(since.value) : null,
);
const choosing = ref(false);
// The select shows "Custom start…" while a time is being picked, but only a
// real duration or time ever reaches the `since` model (and the request).
const selected = ref(since.value);
watch(since, (value) => {
  if (!choosing.value) selected.value = value;
});
const sinceOptions = computed(() => [
  ...PRESETS,
  {
    label: isAbsolute(since.value)
      ? `Since ${formatLogTime(Date.parse(since.value))}`
      : "Custom start…",
    value: isAbsolute(since.value) ? since.value : CUSTOM,
  },
]);

// Focus opens the picker, so dismissing it any way (Escape, a click
// elsewhere) goes through its hide and reverts the select.
async function startChoosing(): Promise<void> {
  choosing.value = true;
  await nextTick();
  document.getElementById("log-since-custom")?.focus();
}

function onSince(): void {
  if (selected.value === CUSTOM) {
    void startChoosing();
    return;
  }
  choosing.value = false;
  if (selected.value === since.value) return;
  since.value = selected.value;
  emit("change");
}

function onPick(at: Date | Date[] | (Date | null)[] | null | undefined): void {
  if (at instanceof Date) customAt.value = at;
}

// Applied when the picker closes, so adjusting the time does not re-stream
// on every click. Closing it without a time keeps the previous window.
function applyCustom(): void {
  choosing.value = false;
  if (!customAt.value) {
    selected.value = since.value;
    return;
  }
  const at = customAt.value.toISOString();
  selected.value = at;
  if (at === since.value) return;
  since.value = at;
  emit("change");
}

function cancelCustom(): void {
  if (choosing.value && !customAt.value) {
    choosing.value = false;
    selected.value = since.value;
  }
}

const TAILS = ["100", "200", "500", "1000", "5000", "10000"];
const tailOptions = computed(() => {
  const values = new Set(TAILS);
  if (tail.value && tail.value !== "all") values.add(tail.value);
  return [
    ...[...values]
      .sort((a, b) => Number(a) - Number(b))
      .map((value) => ({
        label: `Last ${Number(value).toLocaleString()} lines`,
        value,
      })),
    {
      label: `All lines (keeps the latest ${props.keep.toLocaleString()})`,
      value: "all",
    },
  ];
});
</script>

<template>
  <div v-if="props.showSince || props.showTail" class="flex items-center gap-1">
    <div v-if="props.showSince" class="w-36">
      <Select
        v-model="selected"
        :options="sinceOptions"
        option-label="label"
        option-value="value"
        size="small"
        aria-label="Show logs since"
        data-test="log-since"
        @change="onSince"
      />
    </div>
    <div v-if="props.showSince && choosing" class="w-44">
      <DatePicker
        :model-value="customAt"
        show-time
        hour-format="24"
        :max-date="new Date()"
        :manual-input="false"
        size="small"
        placeholder="Pick a start time"
        input-id="log-since-custom"
        aria-label="Show logs since this time"
        data-test="log-since-custom"
        @update:model-value="onPick"
        @hide="applyCustom"
      />
    </div>
    <div v-if="props.showTail" class="w-36">
      <Select
        v-model="tail"
        :options="tailOptions"
        option-label="label"
        option-value="value"
        size="small"
        aria-label="Lines of history"
        data-test="log-tail"
        @change="
          cancelCustom();
          emit('change');
        "
      />
    </div>
  </div>
</template>
