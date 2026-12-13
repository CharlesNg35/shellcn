<script setup lang="ts">
import { computed } from "vue";
import { RouterLink } from "vue-router";
import AppIcon from "../AppIcon.vue";
import EnvironmentTag from "../identity/EnvironmentTag.vue";
import { useConnectionsStore } from "@/stores/connections";
import { useWorkspaceStore } from "@/stores/workspace";
import {
  ConnLiveState,
  useConnectionStatusStore,
} from "@/stores/connectionStatus";
import { ConnectionStatus, type ConnectionSummary } from "@/types/projection";

// A reason marks the card as needing attention and replaces the idle state.
const props = defineProps<{ connection: ConnectionSummary; reason?: string }>();
const emit = defineEmits<{
  menu: [event: MouseEvent, connection: ConnectionSummary];
}>();

const conns = useConnectionsStore();
const ws = useWorkspaceStore();
const live = useConnectionStatusStore();

const pluginTitle = computed(() =>
  conns.pluginTitle(props.connection.protocol),
);

const state = computed(() => {
  const c = props.connection;
  if (props.reason) return { label: props.reason, dot: "bg-rose-400" };
  if (c.status === ConnectionStatus.Offline) {
    return { label: "Agent offline", dot: "bg-rose-400" };
  }
  const s = live.get(c.id);
  if (s?.state === ConnLiveState.Error) {
    return { label: "Failed", dot: "bg-rose-400" };
  }
  if (ws.isConnected(c.id)) {
    return s?.state === ConnLiveState.Connected
      ? { label: "Connected", dot: "bg-emerald-400" }
      : { label: "Connecting", dot: "bg-amber-400" };
  }
  return { label: "Idle", dot: "bg-surface-300 dark:bg-surface-600" };
});
</script>

<template>
  <RouterLink
    :to="{ name: 'connection', params: { id: connection.id } }"
    class="group flex min-w-0 items-center gap-3 rounded-lg border border-surface-200 bg-surface-0 px-3 py-2.5 transition-colors hover:border-primary-300 hover:bg-primary-50/40 focus-visible:ring-2 focus-visible:ring-primary-500/40 focus-visible:outline-none dark:border-surface-800 dark:bg-surface-900 dark:hover:border-primary-800 dark:hover:bg-primary-950/30"
    :data-home-connection="connection.id"
    @contextmenu.prevent="emit('menu', $event, connection)"
  >
    <span
      class="relative flex h-9 w-9 shrink-0 items-center justify-center rounded-md bg-surface-100 text-muted-color dark:bg-surface-800 dark:text-surface-300"
    >
      <AppIcon :icon="connection.icon" :size="17" />
      <span
        class="absolute -right-0.5 -bottom-0.5 h-2.5 w-2.5 rounded-full ring-2 ring-surface-0 dark:ring-surface-900"
        :class="state.dot"
        aria-hidden="true"
      />
    </span>
    <span class="flex min-w-0 flex-1 flex-col">
      <span
        class="flex min-w-0 items-center gap-1.5 text-sm font-medium text-surface-900 dark:text-surface-0"
      >
        <span class="truncate">{{ connection.name }}</span>
        <AppIcon
          v-if="connection.favorite"
          :icon="{ type: 'lucide', value: 'star' }"
          :size="12"
          class="shrink-0 fill-amber-400 text-amber-400"
        />
      </span>
      <span class="flex min-w-0 items-center gap-1.5 text-xs text-muted-color">
        <EnvironmentTag
          v-if="connection.environment"
          :environment="connection.environment"
          size="xs"
        />
        <span class="truncate">{{ pluginTitle }}</span>
        <span aria-hidden="true">·</span>
        <span class="shrink-0">{{ state.label }}</span>
      </span>
    </span>
  </RouterLink>
</template>
