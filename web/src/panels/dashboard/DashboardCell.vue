<script setup lang="ts">
import { computed, provide, ref } from "vue";
import { STREAM_RELOAD } from "@/composables/useStream";
import { useIntersectionObserver } from "@vueuse/core";
import Button from "primevue/button";
import Skeleton from "primevue/skeleton";
import AppIcon from "@/components/AppIcon.vue";
import PanelHost from "../core/PanelHost.vue";
import { provideEmbedded } from "../core/embedded";
import { CONTENT_SIZED } from "./contentSized";
import type {
  Action,
  DashboardCell,
  PanelType,
  ResourceIdentity,
  Row,
} from "@/types/projection";

const props = defineProps<{
  connectionId: string;
  cell: DashboardCell;
  panel: PanelType;
  config: Record<string, unknown>;
  actions: Action[];
  resource: ResourceIdentity | null;
  record: Row | null;
  // Set when the card sits in a fixed-height slot it should fill.
  fill?: boolean;
  // Shows the handle that drags the card, and moves or resizes it by keyboard.
  movable?: boolean;
}>();
const emit = defineEmits<{
  actionDone: [action: Action, result?: Record<string, unknown>];
  select: [row: Row];
  arrange: [event: KeyboardEvent];
}>();

// A cell mounts its panel (and opens its streams and fetches) only once it
// comes near the viewport, then stays mounted so scrolling back is instant.
const root = ref<HTMLElement | null>(null);
const mounted = ref(typeof IntersectionObserver === "undefined");
const { stop } = useIntersectionObserver(
  root,
  ([entry]) => {
    if (!entry?.isIntersecting) return;
    mounted.value = true;
    stop();
  },
  { rootMargin: "200px" },
);

// These panels carry their own refresh control; a second one in the cell
// header would just duplicate it.
const SELF_REFRESHING = new Set<PanelType>([
  "table",
  "file_browser",
  "timeline",
  "graph",
  "trace",
  "kv",
  "document",
]);
const reloadable = computed(() => !SELF_REFRESHING.has(props.panel));

const contentSized = computed(
  () => mounted.value && CONTENT_SIZED.has(props.panel),
);

const generation = ref(0);
provide(STREAM_RELOAD, generation);
provideEmbedded();
function reload(): void {
  generation.value += 1;
}
</script>

<template>
  <section
    ref="root"
    class="flex flex-col overflow-hidden rounded-lg border border-surface-200 bg-surface-0 dark:border-surface-800 dark:bg-surface-900"
    :class="{ 'h-full': fill && !contentSized }"
    :aria-label="cell.label ?? cell.key"
    data-test="dashboard-cell"
    :data-mounted="mounted || undefined"
  >
    <header
      class="flex items-center gap-2 border-b border-surface-200 py-1 pr-1 pl-3 text-sm font-medium text-surface-700 dark:border-surface-800 dark:text-surface-200"
    >
      <Button
        v-if="movable"
        type="button"
        size="small"
        severity="secondary"
        text
        class="-ml-2 cursor-grab"
        data-dashboard-drag
        :aria-label="`Arrange ${cell.label ?? 'panel'}`"
        aria-description="Drag to move, or use arrow keys to move and Shift with arrow keys to resize."
        aria-keyshortcuts="ArrowLeft ArrowRight ArrowUp ArrowDown Shift+ArrowLeft Shift+ArrowRight Shift+ArrowUp Shift+ArrowDown"
        title="Drag to move · arrow keys move · Shift+arrows resize"
        data-test="dashboard-cell-arrange"
        @keydown="emit('arrange', $event)"
      >
        <template #icon>
          <AppIcon
            :icon="{ type: 'lucide', value: 'grip-vertical' }"
            :size="14"
          />
        </template>
      </Button>
      <AppIcon v-if="cell.icon" :icon="cell.icon" :size="15" />
      <h2 class="min-w-0 flex-1 truncate text-sm font-medium">
        {{ cell.label }}
      </h2>
      <Button
        v-if="mounted && reloadable"
        type="button"
        size="small"
        severity="secondary"
        text
        :aria-label="`Reload ${cell.label ?? 'panel'}`"
        title="Reload"
        data-test="dashboard-cell-reload"
        @click="reload"
      >
        <template #icon>
          <AppIcon :icon="{ type: 'lucide', value: 'rotate-cw' }" :size="14" />
        </template>
      </Button>
    </header>
    <div
      class="min-w-0 flex-1"
      :class="contentSized || fill ? 'min-h-0' : 'min-h-80'"
      data-test="dashboard-cell-body"
    >
      <PanelHost
        v-if="mounted"
        :key="generation"
        :panel="panel"
        :connection-id="connectionId"
        :source="cell.source"
        :config="config"
        :resource="resource"
        :record="record"
        :actions="actions"
        @action-done="(action, result) => emit('actionDone', action, result)"
        @select="(row) => emit('select', row)"
      />
      <div v-else class="space-y-3 p-4" aria-busy="true">
        <Skeleton height="1.25rem" width="40%" />
        <Skeleton height="8rem" />
        <Skeleton height="1.25rem" width="70%" />
      </div>
    </div>
  </section>
</template>
