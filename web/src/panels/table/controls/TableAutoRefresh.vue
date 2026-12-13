<script setup lang="ts">
import { computed, useTemplateRef } from "vue";
import Button from "primevue/button";
import Menu from "primevue/menu";
import type { MenuItem } from "primevue/menuitem";
import AppIcon from "@/components/AppIcon.vue";
import { formatInterval } from "./useAutoRefresh";

const props = defineProps<{
  everyMs: number;
  choices: readonly number[];
  paused: boolean;
  iconOnly?: boolean;
}>();

const emit = defineEmits<{ togglePause: []; choose: [ms: number] }>();

const menu = useTemplateRef<InstanceType<typeof Menu>>("menu");

const every = computed(() => formatInterval(props.everyMs));
const pauseLabel = computed(() =>
  props.paused
    ? `Resume auto-refresh (every ${every.value})`
    : `Pause auto-refresh (every ${every.value})`,
);
// Speech-input users say what they see, so the visible text stays a contiguous
// part of the name; axe drops parentheticals before comparing.
const pauseName = computed(() =>
  props.iconOnly
    ? pauseLabel.value
    : `Pause auto-refresh, ${props.paused ? "Paused" : every.value}`,
);
const items = computed<MenuItem[]>(() =>
  props.choices.map((ms) => ({
    label: `Every ${formatInterval(ms)}`,
    checked: ms === props.everyMs,
    command: () => emit("choose", ms),
  })),
);
</script>

<template>
  <span class="inline-flex items-center" data-test="table-auto-refresh">
    <Button
      v-tooltip.bottom="pauseLabel"
      type="button"
      size="small"
      severity="secondary"
      variant="text"
      :aria-label="pauseName"
      :aria-pressed="paused"
      data-test="table-auto-refresh-pause"
      @click="emit('togglePause')"
    >
      <AppIcon
        :icon="{ type: 'lucide', value: paused ? 'play' : 'pause' }"
        :size="14"
      />
      <span v-if="!iconOnly" class="tabular-nums">{{
        paused ? "Paused" : every
      }}</span>
    </Button>
    <Button
      v-tooltip.bottom="'Auto-refresh interval'"
      type="button"
      size="small"
      severity="secondary"
      variant="text"
      aria-label="Auto-refresh interval"
      aria-haspopup="true"
      data-test="table-auto-refresh-interval"
      @click="menu?.toggle($event)"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'chevron-down' }" :size="14" />
    </Button>
    <Menu ref="menu" :model="items" popup data-test="table-auto-refresh-menu">
      <template #item="{ item, props: ip }">
        <a
          v-bind="ip.action"
          class="flex items-center gap-2 px-3 py-1.5 text-xs"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'check' }"
            :size="14"
            :class="item.checked ? '' : 'invisible'"
          />
          <span class="tabular-nums">{{ item.label }}</span>
          <span v-if="item.checked" class="sr-only">(current)</span>
        </a>
      </template>
    </Menu>
  </span>
</template>
