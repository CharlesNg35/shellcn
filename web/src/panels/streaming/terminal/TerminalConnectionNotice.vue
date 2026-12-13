<script setup lang="ts">
import ConnectionNotice from "@/components/shared/ConnectionNotice.vue";
import type { ConnectionState } from "./connectionState";
import type { ReconnectPhase } from "./useAutoReconnect";

defineProps<{
  state: ConnectionState;
  phase: ReconnectPhase;
  reason?: string | null;
  busy?: boolean;
}>();
const emit = defineEmits<{ reconnect: []; cancel: [] }>();
</script>

<template>
  <ConnectionNotice
    data-test="terminal-connection-notice"
    :title="state.label"
    :detail="reason"
    :tone="state.tone === 'down' ? 'down' : 'pending'"
    :action-label="phase === 'waiting' ? 'Reconnect now' : 'Reconnect'"
    :retrying="phase === 'waiting'"
    :disabled="busy"
    @reconnect="emit('reconnect')"
    @cancel="emit('cancel')"
  />
</template>
