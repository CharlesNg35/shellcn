<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import Message from "primevue/message";
import AppIcon from "@/components/AppIcon.vue";
import type { DesktopNotice } from "./desktopState";

const props = defineProps<{ notice: DesktopNotice; reconnecting?: boolean }>();
const emit = defineEmits<{ reconnect: []; cancel: [] }>();

const severity = computed(() => {
  switch (props.notice.tone) {
    case "down":
      return "error";
    case "pending":
      return "warn";
    default:
      return "info";
  }
});

const icon = computed(() => {
  if (props.notice.busy) return "loader-circle";
  if (props.notice.tone === "pending") return "refresh-cw";
  if (props.notice.tone === "info") return "monitor-off";
  return "unplug";
});
</script>

<template>
  <Message
    :severity="severity"
    class="pointer-events-auto w-[min(26rem,calc(100%-2rem))] shadow-lg"
    data-test="desktop-notice"
  >
    <div class="flex min-w-0 flex-col gap-2">
      <div class="flex items-center gap-2">
        <AppIcon
          :icon="{ type: 'lucide', value: icon }"
          :size="16"
          :class="notice.busy ? 'motion-safe:animate-spin' : ''"
        />
        <span class="font-medium">{{ notice.title }}</span>
      </div>
      <p v-if="notice.detail" class="text-xs break-words opacity-80">
        {{ notice.detail }}
      </p>
      <div v-if="notice.action !== 'none'" class="flex flex-wrap gap-2">
        <Button
          type="button"
          size="small"
          :disabled="reconnecting"
          :label="
            notice.action === 'waiting'
              ? 'Reconnect now'
              : (notice.actionLabel ?? 'Reconnect')
          "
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
          v-if="notice.action === 'waiting'"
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
