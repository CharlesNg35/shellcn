<script setup lang="ts">
import { ref, watch } from "vue";

const props = defineProps<{ host: string | null }>();

// The strip keeps the last host while it closes, so it does not empty first.
const shown = ref(props.host);
watch(
  () => props.host,
  (host) => {
    if (host) shown.value = host;
  },
);
</script>

<template>
  <div role="status" data-test="follow-shell-paused" class="sr-only">
    {{ host ? `Terminal is on ${host} — following paused` : "" }}
  </div>
  <div
    aria-hidden="true"
    :inert="!host"
    class="grid shrink-0 transition-[grid-template-rows] duration-200 ease-out motion-reduce:transition-none"
    :class="host ? 'grid-rows-[1fr]' : 'grid-rows-[0fr]'"
  >
    <div class="min-h-0 overflow-hidden">
      <div
        class="flex items-baseline border-b border-surface-200 px-3 py-1 text-xs whitespace-nowrap text-muted-color dark:border-surface-800"
      >
        Terminal is on&nbsp;<span
          v-tooltip.bottom="shown ?? undefined"
          class="max-w-64 truncate"
          >{{ shown }}</span
        >&nbsp;— following paused
      </div>
    </div>
  </div>
</template>
