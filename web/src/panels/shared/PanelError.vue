<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import AppIcon from "@/components/AppIcon.vue";

// tone "info" is a state retrying cannot change, such as a feature that is
// off until someone configures it.
const props = withDefaults(
  defineProps<{
    message: string;
    retryable?: boolean;
    tone?: "error" | "info";
  }>(),
  { retryable: false, tone: "error" },
);
const emit = defineEmits<{ retry: [] }>();
const info = computed(() => props.tone === "info");
</script>

<template>
  <div
    :role="info ? 'status' : 'alert'"
    :data-tone="tone"
    class="flex flex-col items-center justify-center gap-3 px-6 py-10 text-center"
  >
    <span
      class="flex h-11 w-11 items-center justify-center rounded-full"
      :class="
        info
          ? 'bg-sky-50 text-sky-700 dark:bg-sky-950/40 dark:text-sky-300'
          : 'bg-amber-50 text-amber-500 dark:bg-amber-950/40 dark:text-amber-400'
      "
    >
      <AppIcon
        :icon="{ type: 'lucide', value: info ? 'info' : 'triangle-alert' }"
        :size="20"
      />
    </span>
    <p class="max-w-md text-sm text-muted-color">
      {{ message }}
    </p>
    <Button
      v-if="retryable && !info"
      size="small"
      severity="secondary"
      outlined
      @click="emit('retry')"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'refresh-cw' }" :size="14" />
      Retry
    </Button>
    <slot />
  </div>
</template>
