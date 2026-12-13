<script setup lang="ts">
import Select from "primevue/select";
import type {
  ProtocolAdminItem,
  ProtocolAvailability,
} from "@/types/projection";

defineProps<{ protocol: ProtocolAdminItem; saving: boolean }>();
const emit = defineEmits<{ change: [next: ProtocolAvailability] }>();

const availabilityChoices: { label: string; value: ProtocolAvailability }[] = [
  { label: "Enabled", value: "enabled" },
  { label: "Admins only", value: "admin_only" },
  { label: "Disabled", value: "disabled" },
];
</script>

<template>
  <Select
    :model-value="protocol.availability"
    :options="availabilityChoices"
    option-label="label"
    option-value="value"
    :disabled="saving"
    :aria-label="`Availability for ${protocol.title}`"
    fluid
    @update:model-value="emit('change', $event)"
  />
</template>
