<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import Message from "primevue/message";
import AppIcon from "@/components/AppIcon.vue";

// A live session's connection notice over its viewport: what happened, why,
// and Reconnect (plus Stop retrying while an automatic retry is scheduled).
// The panel's own status line is the live region, so this one stays silent.
const props = withDefaults(
  defineProps<{
    title: string;
    detail?: string | null;
    tone?: "down" | "pending" | "info";
    // A reconnect attempt is running.
    busy?: boolean;
    // Label of the reconnect button; none is shown without one.
    actionLabel?: string;
    // An automatic retry is scheduled and can be stopped.
    retrying?: boolean;
    disabled?: boolean;
  }>(),
  {
    detail: null,
    tone: "down",
    busy: false,
    actionLabel: undefined,
    retrying: false,
    disabled: false,
  },
);
const emit = defineEmits<{ reconnect: []; cancel: [] }>();

const severity = computed(() =>
  props.tone === "down" ? "error" : props.tone === "pending" ? "warn" : "info",
);
const icon = computed(() => {
  if (props.busy) return "loader-circle";
  if (props.tone === "pending") return "refresh-cw";
  if (props.tone === "info") return "monitor-off";
  return "unplug";
});
const noLiveRegion = {
  root: { role: undefined, "aria-live": undefined, "aria-atomic": undefined },
};
</script>

<template>
  <Message
    :severity="severity"
    class="pointer-events-auto max-w-[min(32rem,calc(100%-1.5rem))] shadow-lg"
    :pt="noLiveRegion"
  >
    <div class="flex min-w-0 flex-col gap-2">
      <div class="flex items-center gap-2">
        <AppIcon
          :icon="{ type: 'lucide', value: icon }"
          :size="15"
          :class="busy ? 'motion-safe:animate-spin' : ''"
        />
        <span class="font-medium">{{ title }}</span>
      </div>
      <p v-if="detail" class="text-xs break-words opacity-80">{{ detail }}</p>
      <div v-if="actionLabel" class="flex flex-wrap gap-2">
        <Button
          type="button"
          size="small"
          :disabled="disabled"
          :label="actionLabel"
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
          v-if="retrying"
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
