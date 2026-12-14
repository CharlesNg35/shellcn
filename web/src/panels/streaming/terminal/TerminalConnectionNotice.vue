<script setup lang="ts">
import { computed } from "vue";
import ConnectionNotice from "@/components/shared/ConnectionNotice.vue";
import { sentence } from "@/lib/format";
import type { ConnectionState } from "./connectionState";
import type { ReconnectPhase } from "./useAutoReconnect";

const props = defineProps<{
  state: ConnectionState;
  phase: ReconnectPhase;
  reason?: string | null;
  busy?: boolean;
  compact?: boolean;
}>();
const emit = defineEmits<{ reconnect: []; cancel: [] }>();

const reasonText = computed(() => sentence(props.reason) || null);
</script>

<template>
  <ConnectionNotice
    data-test="terminal-connection-notice"
    :title="state.label"
    :detail="reasonText"
    :tone="state.tone === 'down' ? 'down' : 'pending'"
    :action-label="
      state.final
        ? undefined
        : phase === 'waiting'
          ? 'Reconnect now'
          : 'Reconnect'
    "
    :retrying="phase === 'waiting'"
    :disabled="busy"
    :compact="compact"
    @reconnect="emit('reconnect')"
    @cancel="emit('cancel')"
  />
</template>
