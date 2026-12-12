<script setup lang="ts">
import { computed, inject } from "vue";
import PanelError from "@/panels/shared/PanelError.vue";
import { panelRetryKey } from "./panelErrors";

const props = defineProps<{ error?: Error }>();
const retry = inject(panelRetryKey, null);

const message = computed(() =>
  props.error?.message.includes("timed out")
    ? "This panel is taking too long to load. Check your connection and retry."
    : "This panel could not be loaded. The app may have been updated; retry or reload the page.",
);
</script>

<template>
  <PanelError
    :message="message"
    :retryable="Boolean(retry)"
    @retry="retry?.()"
  />
</template>
