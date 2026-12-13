<script setup lang="ts">
import { computed, useId } from "vue";
import AppIcon from "./AppIcon.vue";
import { useConnectionsStore } from "../stores/connections";
import { useConnectionPresence } from "../composables/useConnectionPresence";
import type { ConnectionSummary } from "../types/projection";
import EnvironmentTag from "./identity/EnvironmentTag.vue";

const props = defineProps<{
  connection: ConnectionSummary;
  active: boolean;
  dragging?: boolean;
  highlighted?: boolean;
  collapsed?: boolean;
}>();

const emit = defineEmits<{
  open: [connection: ConnectionSummary];
  menu: [event: MouseEvent, connection: ConnectionSummary];
}>();

const conns = useConnectionsStore();
const pluginTitle = computed(() =>
  conns.pluginTitle(props.connection.protocol),
);

const { dotClass, label: dotTitle } = useConnectionPresence(
  () => props.connection,
);

const statusId = useId();

function shareTitle(c: ConnectionSummary): string {
  if (c.sharedWithMe) {
    const by = c.ownerName ? `Shared by ${c.ownerName}` : "Shared with you";
    return `${by} · ${c.access ?? "view"}`;
  }
  if (c.sharedByMe) return "Shared by you";
  return "";
}
</script>

<template>
  <div
    class="connection-sidebar-drag-item flex items-center rounded-md text-left text-sm transition-colors"
    :data-connection-id="connection.id"
    :class="[
      collapsed
        ? 'mx-auto h-10 w-10 justify-center'
        : 'group mx-1 h-10 w-[calc(100%-0.5rem)] gap-2.5 overflow-hidden px-2',
      !collapsed &&
        !dragging &&
        'hover:bg-surface-100 dark:hover:bg-surface-800',
      !collapsed &&
        !active &&
        highlighted &&
        'bg-surface-100 dark:bg-surface-800',
      !collapsed &&
        active &&
        'bg-primary-50 font-medium text-primary-700 ring-1 ring-primary-200/70 dark:bg-primary-950/40 dark:text-primary-200 dark:ring-primary-900/60',
    ]"
    @contextmenu.prevent="emit('menu', $event, connection)"
  >
    <button
      v-if="collapsed"
      v-tooltip.right="connection.name"
      type="button"
      tabindex="-1"
      class="relative flex h-9 w-9 items-center justify-center rounded-full text-muted-color transition-colors"
      :class="[
        !dragging &&
          !active &&
          'hover:bg-surface-100 dark:hover:bg-surface-800',
        !active && highlighted && 'bg-surface-100 dark:bg-surface-800',
        active &&
          'bg-primary-50 text-primary-700 ring-1 ring-primary-200/70 dark:bg-primary-950/40 dark:text-primary-200 dark:ring-primary-900/60',
      ]"
      :aria-label="`Open ${connection.name}`"
      :aria-describedby="statusId"
      :aria-current="active ? 'page' : undefined"
      @click="emit('open', connection)"
    >
      <AppIcon :icon="connection.icon" :size="16" />
      <span
        class="absolute right-0 bottom-0 h-2 w-2 rounded-full ring-2 ring-surface-50 dark:ring-surface-900"
        :class="dotClass"
        :title="dotTitle"
        aria-hidden="true"
      />
      <span :id="statusId" class="sr-only">{{ dotTitle }}</span>
    </button>

    <template v-else>
      <span class="shrink-0 rounded p-0.5 text-muted-color" aria-hidden="true">
        <AppIcon :icon="connection.icon" :size="16" />
      </span>
      <button
        type="button"
        tabindex="-1"
        class="flex min-w-0 flex-1 flex-col overflow-hidden rounded text-left focus-visible:ring-2 focus-visible:ring-primary-500/40 focus-visible:outline-none"
        :title="connection.name"
        :aria-describedby="statusId"
        @click="emit('open', connection)"
      >
        <!-- The name comes from the visible text, so it always contains it. -->
        <span class="sr-only">Open </span>
        <span
          class="block max-w-full truncate text-surface-800 dark:text-surface-100"
          :title="connection.name"
        >
          {{ connection.name }}<span class="sr-only">,</span>
        </span>
        <span
          class="flex max-w-full min-w-0 items-center gap-1.5 text-xs"
          :class="
            active
              ? 'text-primary-700 dark:text-primary-300'
              : 'text-muted-color'
          "
        >
          <EnvironmentTag
            v-if="connection.environment"
            :environment="connection.environment"
            size="xs"
          />
          <span class="truncate">{{ pluginTitle }}</span>
        </span>
      </button>
      <AppIcon
        v-if="connection.favorite"
        :icon="{ type: 'lucide', value: 'star' }"
        :size="13"
        class="shrink-0 fill-amber-400 text-amber-400"
        title="Favourite"
      />
      <AppIcon
        v-if="connection.sharedWithMe || connection.sharedByMe"
        :icon="{
          type: 'lucide',
          value: connection.sharedWithMe ? 'users' : 'share-2',
        }"
        :size="14"
        class="shrink-0 text-muted-color"
        :title="shareTitle(connection)"
      />
      <span
        class="h-2 w-2 shrink-0 rounded-full"
        :class="dotClass"
        :title="dotTitle"
        aria-hidden="true"
      />
      <span :id="statusId" class="sr-only">{{ dotTitle }}</span>
    </template>
  </div>
</template>
