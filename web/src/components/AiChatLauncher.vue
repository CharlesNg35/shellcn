<script setup lang="ts">
import {
  computed,
  defineAsyncComponent,
  h,
  onMounted,
  onUnmounted,
  ref,
  watch,
} from "vue";
import Button from "primevue/button";
import Drawer from "primevue/drawer";
import AppIcon from "./AppIcon.vue";
import { drawerRoot } from "../primevue/preset";
import { useAiChatStore } from "../stores/aiChat";
import { useAiProvidersStore } from "../stores/aiProviders";
import { registerConnectionCleanup } from "../stores/connectionCleanup";
import { useNotify } from "../composables/useNotify";

const props = defineProps<{
  connectionId: string;
  connected: boolean;
  aiMode?: string;
}>();

const aiProviders = useAiProvidersStore();
const aiChat = useAiChatStore();
const open = ref(false);
const opened = ref(false); // mount the panel only once the drawer is first opened
let unregisterConnectionCleanup: (() => void) | undefined;
const visible = computed(
  () => aiProviders.available && props.connected && props.aiMode !== "disabled",
);
const chatState = computed(() => aiChat.state(props.connectionId));
const awaitingApproval = computed(() =>
  Boolean(chatState.value.pendingConfirm),
);
const launcherLabel = computed(() => {
  if (open.value) return "Close AI assistant";
  return awaitingApproval.value
    ? "Open AI assistant, an action is waiting for approval"
    : "Open AI assistant";
});
const panel = ref<{ focusEntry: () => void } | null>(null);
const notify = useNotify();

// Closing the drawer keeps a pending action pending (the turn waits on it),
// so say so and keep a marker on the launcher until it is answered.
function onHide(): void {
  if (!awaitingApproval.value) return;
  notify.warn(
    "Assistant action still waiting",
    "The assistant is paused until you approve or reject it. Reopen the assistant to answer.",
  );
}

const drawerDismissable = computed(
  () => chatState.value.runState === "idle" && !chatState.value.pendingConfirm,
);

const AiChatPanel = defineAsyncComponent({
  loader: () => import("../panels/ai/AiChatPanel.vue"),
  delay: 150,
  timeout: 20000,
  loadingComponent: {
    render: () =>
      h(
        "div",
        {
          class:
            "flex h-full items-center justify-center text-sm text-muted-color",
        },
        [
          h("span", {
            class:
              "h-5 w-5 animate-spin rounded-full border-2 border-surface-200 border-t-primary-500",
            role: "status",
            "aria-label": "Loading assistant",
          }),
        ],
      ),
  },
  errorComponent: {
    setup() {
      return () =>
        h(
          "div",
          {
            class:
              "flex h-full flex-col items-center justify-center gap-3 text-sm text-muted-color",
          },
          [
            h("span", "Failed to load the assistant."),
            h(Button, {
              label: "Reload",
              size: "small",
              severity: "secondary",
              outlined: true,
              onClick: () => window.location.reload(),
            }),
          ],
        );
    },
  },
});

function toggle(): void {
  open.value = !open.value;
  if (open.value) opened.value = true;
}

onMounted(async () => {
  unregisterConnectionCleanup = registerConnectionCleanup((connectionId) => {
    if (connectionId !== props.connectionId) return;
    open.value = false;
    aiChat.stop(connectionId, { clearQueue: true });
  });
  try {
    await aiProviders.load();
  } catch {
    return;
  }
});

onUnmounted(() => {
  unregisterConnectionCleanup?.();
  unregisterConnectionCleanup = undefined;
});

watch(visible, (next) => {
  if (!next) open.value = false;
});
</script>

<template>
  <Button
    v-if="visible"
    text
    rounded
    severity="secondary"
    title="AI assistant"
    class="relative"
    :aria-label="launcherLabel"
    @click="toggle"
  >
    <AppIcon :icon="{ type: 'lucide', value: 'sparkles' }" :size="17" />
    <span
      v-if="awaitingApproval && !open"
      class="absolute top-1 right-1 h-2 w-2 rounded-full bg-amber-500 ring-2 ring-surface-0 dark:ring-surface-900"
      aria-hidden="true"
      data-test="ai-awaiting-approval"
    />
  </Button>

  <Drawer
    v-model:visible="open"
    position="right"
    :dismissable="drawerDismissable"
    header="Assistant"
    :pt="{
      root: drawerRoot('max-w-lg'),
      header: 'hidden',
      content: 'flex min-h-0 flex-1 flex-col p-0',
    }"
    @after-show="panel?.focusEntry()"
    @hide="onHide"
  >
    <AiChatPanel
      v-if="opened"
      ref="panel"
      :connection-id="connectionId"
      class="h-full"
      @close="open = false"
    />
  </Drawer>
</template>
