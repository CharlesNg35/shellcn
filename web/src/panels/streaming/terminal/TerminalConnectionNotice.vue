<script setup lang="ts">
import Button from "primevue/button";
import Message from "primevue/message";
import AppIcon from "@/components/AppIcon.vue";
import type { ConnectionState } from "./connectionState";
import type { ReconnectPhase } from "./useAutoReconnect";

defineProps<{
  state: ConnectionState;
  phase: ReconnectPhase;
  reason?: string | null;
  busy?: boolean;
}>();
const emit = defineEmits<{ reconnect: []; cancel: [] }>();

// The toolbar's status region already announces the phase; a second, assertive
// region here would repeat it.
const noLiveRegion = {
  root: { role: undefined, "aria-live": undefined, "aria-atomic": undefined },
};
</script>

<template>
  <Message
    :severity="state.tone === 'down' ? 'error' : 'warn'"
    class="pointer-events-auto max-w-[min(32rem,calc(100%-1.5rem))] shadow-lg"
    data-test="terminal-connection-notice"
    :pt="noLiveRegion"
  >
    <div class="flex min-w-0 flex-col gap-2">
      <div class="flex items-center gap-2">
        <AppIcon
          :icon="{
            type: 'lucide',
            value: state.tone === 'down' ? 'unplug' : 'refresh-cw',
          }"
          :size="15"
        />
        <span class="font-medium">{{ state.label }}</span>
      </div>
      <p v-if="reason" class="text-xs break-words opacity-80">{{ reason }}</p>
      <div class="flex flex-wrap gap-2">
        <Button
          type="button"
          size="small"
          :disabled="busy"
          :label="phase === 'waiting' ? 'Reconnect now' : 'Reconnect'"
          @click="emit('reconnect')"
        >
          <template #icon>
            <AppIcon
              :icon="{ type: 'lucide', value: 'refresh-cw' }"
              :size="14"
            />
          </template>
        </Button>
        <Button
          v-if="phase === 'waiting'"
          type="button"
          size="small"
          severity="secondary"
          text
          label="Stop retrying"
          @click="emit('cancel')"
        />
      </div>
    </div>
  </Message>
</template>
