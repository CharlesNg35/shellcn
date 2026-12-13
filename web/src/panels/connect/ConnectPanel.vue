<script setup lang="ts">
import { computed, onActivated, onDeactivated, ref, toRef, watch } from "vue";
import Button from "primevue/button";
import { useAgentState } from "@/composables/useAgentState";
import AppIcon from "@/components/AppIcon.vue";
import AppAlert from "@/components/AppAlert.vue";
import EnvironmentTag from "@/components/identity/EnvironmentTag.vue";
import { isProduction } from "@/components/identity/environment";
import type { ConnectionSummary } from "@/types/projection";
import type { TrustChallenge } from "@/api/connectionSession";
import TrustChallengeCard from "./TrustChallengeCard.vue";
import { connectErrorView } from "./connectError";

const props = defineProps<{
  connectionId: string;
  connection?: ConnectionSummary;
  connecting?: boolean;
  errorMessage?: string;
  trust?: TrustChallenge;
  trusting?: boolean;
  errorCause?: string;
  pluginTitle?: string;
  canEdit?: boolean;
}>();
const emit = defineEmits<{
  connect: [];
  enroll: [];
  trust: [value: string];
  edit: [];
}>();

const isAgent = computed(() => props.connection?.transport === "agent");
const connectionError = computed(() => props.errorMessage?.trim() ?? "");
const errorView = computed(() =>
  connectionError.value
    ? connectErrorView(connectionError.value, props.errorCause)
    : null,
);
const showDetails = ref(false);
watch(connectionError, () => (showDetails.value = false));
const prod = computed(() => isProduction(props.connection?.environment));
const active = ref(true);

const agent = useAgentState(toRef(props, "connectionId"));
const canConnect = computed(() => !isAgent.value || agent.online.value);
// Until the first state resolves we don't know if the agent is up; show a neutral
// "checking" state so an already-online agent doesn't flash "waiting → connected".
const checking = computed(() => isAgent.value && !agent.ready.value);
// Agent is the gate: once we know it's offline, "Connect" isn't actionable and
// the real next step is enrolling the agent.
const gated = computed(
  () => isAgent.value && agent.ready.value && !agent.online.value,
);

const agentTone = computed(() => {
  if (checking.value)
    return "bg-surface-300 motion-safe:animate-pulse dark:bg-surface-600";
  switch (agent.status.value) {
    case "online":
      return "bg-emerald-400";
    case "pending":
      return "bg-amber-400 motion-safe:animate-pulse";
    case "unenrolled":
      return "bg-surface-400 dark:bg-surface-500";
    default:
      return "bg-rose-400";
  }
});
const agentLabel = computed(() => {
  if (checking.value) return "Checking agent…";
  switch (agent.status.value) {
    case "online":
      return "Agent connected";
    case "pending":
      return "Waiting for agent";
    case "unenrolled":
      return "Agent not set up";
    case "error":
      return "Agent error";
    default:
      return "Agent offline";
  }
});

function syncAgentPolling(): void {
  if (active.value && isAgent.value) agent.start();
  else agent.stop();
}

watch([() => props.connectionId, isAgent], syncAgentPolling, {
  immediate: true,
});
onActivated(() => {
  if (active.value) return;
  active.value = true;
  syncAgentPolling();
});
onDeactivated(() => {
  active.value = false;
  agent.stop();
});
</script>

<template>
  <div class="flex h-full overflow-auto p-8">
    <div
      class="m-auto flex w-full max-w-md flex-col items-center gap-5 text-center"
    >
      <span
        class="flex h-16 w-16 items-center justify-center rounded-2xl bg-surface-100 text-surface-600 dark:bg-surface-800 dark:text-surface-400"
      >
        <AppIcon :icon="connection?.icon" :size="28" />
      </span>

      <div class="w-full min-w-0 space-y-1">
        <h2 class="text-lg font-semibold text-surface-900 dark:text-surface-0">
          Not connected
        </h2>
        <p
          class="flex flex-wrap items-center justify-center gap-1.5 text-sm wrap-break-word text-muted-color"
        >
          <EnvironmentTag
            v-if="connection?.environment"
            :environment="connection.environment"
          />
          <span
            >{{ connection?.name ?? connectionId }} ·
            {{ pluginTitle ?? connection?.protocol }}</span
          >
        </p>
      </div>

      <AppAlert
        v-if="prod"
        tone="warning"
        title="Production environment"
        class="w-full text-left"
      >
        Changes made here affect production systems.
      </AppAlert>

      <!-- Agent reachability: a session can only open once the tunnel is up. -->
      <div
        v-if="isAgent"
        class="flex items-center gap-2 rounded-full border border-surface-200 px-3 py-1 text-xs dark:border-surface-800"
      >
        <span class="h-2 w-2 rounded-full" :class="agentTone" />
        <span class="font-medium text-surface-600 dark:text-surface-300">
          {{ agentLabel }}
        </span>
      </div>

      <div class="flex items-center gap-2">
        <Button v-if="gated" @click="emit('enroll')">Set up agent</Button>
        <Button
          :disabled="!canConnect || connecting"
          :severity="gated || checking ? 'secondary' : undefined"
          :outlined="gated || checking"
          data-test="connect-button"
          @click="emit('connect')"
        >
          <AppIcon
            :icon="{
              type: 'lucide',
              value: errorView ? 'rotate-cw' : 'play',
            }"
            :size="16"
            :loading="connecting"
          />
          {{ errorView ? "Retry" : "Connect" }}
        </Button>
        <Button
          v-if="errorView && canEdit"
          severity="secondary"
          outlined
          data-test="edit-connection"
          @click="emit('edit')"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'pencil' }" :size="15" />
          Edit connection
        </Button>
      </div>

      <TrustChallengeCard
        v-if="trust"
        :challenge="trust"
        :trusting="trusting"
        :can-trust="connection?.canManage !== false"
        @trust="emit('trust', $event)"
      />
      <div
        v-else-if="errorView"
        class="w-full text-left"
        data-test="connect-error"
      >
        <AppAlert tone="danger" :title="errorView.title">
          <p>{{ errorView.hint }}</p>
          <Button
            v-if="errorView.detail"
            text
            size="small"
            severity="secondary"
            class="mt-1 -ml-2"
            :aria-expanded="showDetails"
            aria-controls="connect-error-detail"
            @click="showDetails = !showDetails"
          >
            <AppIcon
              :icon="{
                type: 'lucide',
                value: showDetails ? 'chevron-down' : 'chevron-right',
              }"
              :size="14"
            />
            Technical details
          </Button>
          <pre
            v-show="showDetails"
            id="connect-error-detail"
            class="mt-1 max-h-40 overflow-auto rounded bg-surface-950/5 p-2 font-mono text-xs whitespace-pre-wrap dark:bg-black/30"
            >{{ errorView.detail }}</pre
          >
        </AppAlert>
      </div>

      <p v-if="gated" class="text-xs text-muted-color">
        Connect becomes available once the agent is online.
      </p>
    </div>
  </div>
</template>
