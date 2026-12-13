<script setup lang="ts">
import { computed } from "vue";
import Select from "primevue/select";

const props = defineProps<{
  showSince: boolean;
  showTail: boolean;
  // The viewer keeps at most this many lines, whatever the server sends.
  keep: number;
}>();
const since = defineModel<string>("since", { required: true });
const tail = defineModel<string>("tail", { required: true });
const emit = defineEmits<{ change: [] }>();

const sinceOptions = [
  { label: "All time", value: "all" },
  { label: "Last 5 min", value: "5m" },
  { label: "Last 15 min", value: "15m" },
  { label: "Last hour", value: "1h" },
  { label: "Last 6 hours", value: "6h" },
  { label: "Last 24 hours", value: "24h" },
  { label: "Last 7 days", value: "168h" },
];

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
    <div v-if="props.showSince" class="w-32">
      <Select
        v-model="since"
        :options="sinceOptions"
        option-label="label"
        option-value="value"
        size="small"
        aria-label="Show logs since"
        data-test="log-since"
        @change="emit('change')"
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
        @change="emit('change')"
      />
    </div>
  </div>
</template>
