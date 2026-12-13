<script setup lang="ts">
import Button from "primevue/button";
import AppIcon from "./AppIcon.vue";
import { retryAfterChunkError } from "@/lib/chunkErrors";

defineProps<{ reason?: "chunk" | "server" }>();
</script>

<template>
  <div
    class="fixed inset-0 z-[60] flex flex-col items-center justify-center gap-4 bg-surface-50 px-6 text-center dark:bg-surface-950"
    role="alert"
    data-test="chunk-load-error"
  >
    <AppIcon
      :icon="{ type: 'lucide', value: 'triangle-alert' }"
      :size="36"
      class="text-muted-color"
    />
    <h1 class="text-lg font-semibold text-surface-900 dark:text-surface-0">
      ShellCN could not finish loading
    </h1>
    <p v-if="reason === 'server'" class="max-w-md text-sm text-muted-color">
      The server did not answer while checking your session. This happens when
      the network changes or the gateway restarts; your session is kept.
    </p>
    <p v-else class="max-w-md text-sm text-muted-color">
      Part of the app failed to download. This happens when the network changes
      or ShellCN was updated while this page was open.
    </p>
    <Button label="Retry" @click="retryAfterChunkError">
      <template #icon>
        <AppIcon :icon="{ type: 'lucide', value: 'refresh-cw' }" :size="15" />
      </template>
    </Button>
  </div>
</template>
