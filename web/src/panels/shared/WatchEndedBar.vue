<script setup lang="ts">
import StreamStatusBar from "../streaming/StreamStatusBar.vue";

// Shown once a panel's live watch gave up for good (access ended or the
// stream was refused): the data on screen is no longer kept current.
defineProps<{ reason: string | null }>();
const emit = defineEmits<{ reconnect: [] }>();
</script>

<template>
  <StreamStatusBar
    v-if="reason !== null"
    status="disconnected"
    note="Live updates stopped"
    :error="reason || null"
    can-reconnect
    data-test="watch-ended"
    @reconnect="emit('reconnect')"
  />
</template>
