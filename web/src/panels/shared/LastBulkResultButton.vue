<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import AppIcon from "@/components/AppIcon.vue";
import { lastBulkResult, showBulkResult } from "./bulkResult";

const props = defineProps<{ connectionId: string }>();

const result = computed(() =>
  lastBulkResult.value?.connectionId === props.connectionId
    ? lastBulkResult.value
    : null,
);
const failed = computed(
  () => result.value?.outcomes.filter((o) => o.error).length ?? 0,
);
</script>

<template>
  <Button
    v-if="result"
    v-tooltip.bottom="`${result.title}: ${failed} failed`"
    type="button"
    size="small"
    severity="warn"
    variant="text"
    label="Last bulk result"
    :aria-label="`Last bulk result: ${result.title}, ${failed} failed`"
    @click="showBulkResult(result)"
  >
    <template #icon>
      <AppIcon :icon="{ type: 'lucide', value: 'list-checks' }" :size="15" />
    </template>
  </Button>
</template>
