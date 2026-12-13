<script setup lang="ts">
import { computed, useId } from "vue";
import Button from "primevue/button";
import Message from "primevue/message";
import Tooltip from "primevue/tooltip";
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
    // A small viewport: one line, with the detail in a tooltip.
    compact?: boolean;
  }>(),
  {
    detail: null,
    tone: "down",
    busy: false,
    actionLabel: undefined,
    retrying: false,
    disabled: false,
    compact: false,
  },
);
const vTooltip = Tooltip;
const detailId = useId();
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
    v-if="compact"
    :severity="severity"
    class="pointer-events-auto max-w-full min-w-0 px-2! py-1! shadow-lg"
    :pt="noLiveRegion"
  >
    <div class="flex min-w-0 items-center gap-1.5">
      <span
        v-tooltip.top="detail ? { value: detail, showDelay: 150 } : null"
        class="flex min-w-0 items-center gap-1.5"
        :tabindex="detail ? 0 : undefined"
        :aria-describedby="detail ? detailId : undefined"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: icon }"
          :size="14"
          :class="busy ? 'motion-safe:animate-spin' : ''"
        />
        <span class="truncate text-xs font-medium">{{ title }}</span>
        <AppIcon
          v-if="detail"
          :icon="{ type: 'lucide', value: 'info' }"
          :size="12"
          class="shrink-0 opacity-70"
          aria-hidden="true"
        />
      </span>
      <span v-if="detail" :id="detailId" class="sr-only">{{ detail }}</span>
      <Button
        v-if="actionLabel"
        v-tooltip.top="actionLabel"
        type="button"
        size="small"
        text
        :disabled="disabled"
        :aria-label="actionLabel"
        :pt="{
          root: 'flex h-6 w-6 shrink-0 items-center justify-center rounded p-0 hover:bg-black/5 dark:hover:bg-white/10',
        }"
        @click="emit('reconnect')"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'refresh-cw' }" :size="13" />
      </Button>
    </div>
  </Message>
  <Message
    v-else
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
