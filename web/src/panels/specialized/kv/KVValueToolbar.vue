<script setup lang="ts">
import Select from "primevue/select";
import SelectButton from "primevue/selectbutton";
import Tag from "primevue/tag";
import AppIcon from "@/components/AppIcon.vue";
import type { KVDetail } from "./types";

defineProps<{
  detail: KVDetail | null;
  typeOptions: { label: string; value: string }[];
  // The type is chosen only while the raw value is being edited.
  pickType: boolean;
  // Collections can be shown member by member or as one raw value.
  canSwitchView: boolean;
}>();
const type = defineModel<string>("type", { required: true });
const valueView = defineModel<"members" | "raw">("valueView", {
  required: true,
});

const viewOptions = [
  {
    label: "Members",
    value: "members",
    icon: { type: "lucide" as const, value: "table-2" },
  },
  {
    label: "Raw",
    value: "raw",
    icon: { type: "lucide" as const, value: "braces" },
  },
];
</script>

<template>
  <div class="flex flex-wrap items-end gap-3">
    <div v-if="pickType" class="w-40">
      <label class="mb-1 block text-xs text-muted-color">Type</label>
      <Select
        v-model="type"
        :options="typeOptions"
        option-label="label"
        option-value="value"
        aria-label="Type"
      />
    </div>
    <Tag
      v-else-if="detail"
      :value="detail.type || 'string'"
      severity="secondary"
      aria-label="Type"
    />
    <SelectButton
      v-if="canSwitchView"
      v-model="valueView"
      :options="viewOptions"
      option-label="label"
      option-value="value"
      :allow-empty="false"
      aria-label="Value view"
      size="small"
    >
      <template #option="{ option }">
        <AppIcon :icon="option.icon" :size="14" :title="option.label" />
        <span class="sr-only">{{ option.label }}</span>
      </template>
    </SelectButton>
  </div>
</template>
