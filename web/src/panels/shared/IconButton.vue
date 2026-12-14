<script setup lang="ts">
import Button from "primevue/button";
import AppIcon from "@/components/AppIcon.vue";

// An icon-only PrimeVue Button for row and toolbar actions, named by its label
// for screen readers and as a tooltip. Other Button props fall through.
defineProps<{ icon: string; label: string }>();
</script>

<template>
  <Button
    type="button"
    text
    rounded
    size="small"
    severity="secondary"
    :aria-label="label"
    :title="label"
  >
    <AppIcon :icon="{ type: 'lucide', value: icon }" :size="14" />
  </Button>
</template>
