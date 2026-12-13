<script setup lang="ts">
import { useId } from "vue";
import Button from "primevue/button";
import SelectButton from "primevue/selectbutton";
import { segmentTextOption } from "@/primevue/preset";
import AppIcon from "../AppIcon.vue";

defineProps<{
  downloadHref: string;
  downloadName: string;
  disabled?: boolean;
}>();
const rate = defineModel<number>("rate", { required: true });

const labelId = useId();
const rates = [0.5, 1, 1.25, 1.5, 2].map((value) => ({
  label: `${value}x`,
  value,
}));
</script>

<template>
  <div
    class="flex flex-wrap items-center justify-between gap-2 border-t border-surface-200 px-3 py-2 dark:border-surface-700"
  >
    <div class="flex items-center gap-2">
      <span :id="labelId" class="text-xs text-muted-color">Playback speed</span>
      <SelectButton
        v-model="rate"
        :options="rates"
        option-label="label"
        option-value="value"
        :allow-empty="false"
        :disabled="disabled"
        size="small"
        :aria-labelledby="labelId"
        :pt="{
          pcToggleButton: {
            root: {
              class: segmentTextOption(
                'disabled:pointer-events-none disabled:opacity-50',
              ),
            },
          },
        }"
      >
        <template #option="{ option }">{{ option.label }}</template>
      </SelectButton>
    </div>
    <Button v-if="disabled" size="small" severity="secondary" text disabled>
      <AppIcon :icon="{ type: 'lucide', value: 'download' }" :size="15" />
      Download
    </Button>
    <Button
      v-else
      as="a"
      size="small"
      severity="secondary"
      text
      :href="downloadHref"
      :download="downloadName"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'download' }" :size="15" />
      Download
    </Button>
  </div>
</template>
