<script setup lang="ts">
import { computed, ref, watch } from "vue";
import Button from "primevue/button";
import Dialog from "primevue/dialog";
import InputNumber from "primevue/inputnumber";
import RadioButton from "primevue/radiobutton";
import Select from "primevue/select";
import { dialogRoot } from "@/primevue/preset";
import { formatDurationSeconds } from "@/lib/format";

const props = defineProps<{
  keyName: string;
  ttl?: number | null;
  busy: boolean;
}>();
const visible = defineModel<boolean>("visible", { default: false });
const emit = defineEmits<{ submit: [seconds: number] }>();

const units = [
  { label: "seconds", value: 1 },
  { label: "minutes", value: 60 },
  { label: "hours", value: 3600 },
  { label: "days", value: 86400 },
];

const mode = ref<"persist" | "expire">("persist");
const amount = ref<number | null>(60);
const unit = ref(60);

// Opens on the key's current expiry in the largest unit that keeps it whole.
watch(visible, (open) => {
  if (!open) return;
  const ttl = props.ttl ?? -1;
  if (ttl <= 0) {
    mode.value = "persist";
    amount.value = 1;
    unit.value = 3600;
    return;
  }
  mode.value = "expire";
  const best =
    [...units].reverse().find((u) => ttl % u.value === 0) ?? units[0]!;
  unit.value = best.value;
  amount.value = ttl / best.value;
});

const seconds = computed(() =>
  mode.value === "persist" ? 0 : Math.round((amount.value ?? 0) * unit.value),
);
const canSubmit = computed(
  () => !props.busy && (mode.value === "persist" || seconds.value > 0),
);

function submit(): void {
  if (canSubmit.value) emit("submit", seconds.value);
}
</script>

<template>
  <Dialog
    v-model:visible="visible"
    modal
    header="Key expiry"
    :pt="{ root: dialogRoot('max-w-md') }"
  >
    <form class="flex flex-col gap-4" @submit.prevent="submit">
      <p class="truncate text-xs text-surface-500 dark:text-surface-400">
        <span class="font-mono">{{ keyName }}</span> ·
        {{
          ttl && ttl > 0
            ? `expires in ${formatDurationSeconds(ttl)}`
            : "never expires"
        }}
      </p>
      <fieldset class="flex flex-col gap-3">
        <legend class="sr-only">Expiry</legend>
        <label class="flex items-center gap-2 text-sm">
          <RadioButton v-model="mode" value="persist" input-id="ttl-persist" />
          Never expires
        </label>
        <div class="flex flex-wrap items-center gap-2 text-sm">
          <label class="flex items-center gap-2">
            <RadioButton v-model="mode" value="expire" input-id="ttl-expire" />
            Expires in
          </label>
          <InputNumber
            v-model="amount"
            :min="1"
            :max-fraction-digits="0"
            :disabled="mode !== 'expire'"
            aria-label="Expiry amount"
            input-class="w-24"
          />
          <Select
            v-model="unit"
            :options="units"
            option-label="label"
            option-value="value"
            :disabled="mode !== 'expire'"
            aria-label="Expiry unit"
            class="w-28"
          />
        </div>
      </fieldset>
      <div class="flex justify-end gap-2">
        <Button
          type="button"
          label="Cancel"
          severity="secondary"
          outlined
          :disabled="busy"
          @click="visible = false"
        />
        <Button
          type="submit"
          label="Apply"
          :loading="busy"
          :disabled="!canSubmit"
        />
      </div>
    </form>
  </Dialog>
</template>
