<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from "vue";
import { useRoute } from "vue-router";
import Button from "primevue/button";
import AiMessageList from "./AiMessageList.vue";
import AiComposer from "./AiComposer.vue";
import AiConversationList from "./AiConversationList.vue";
import AiActionConfirm from "./AiActionConfirm.vue";
import AiModelSwitcher from "./AiModelSwitcher.vue";
import AiQueuedMessages from "./AiQueuedMessages.vue";
import AppIcon from "@/components/AppIcon.vue";
import { useAiChatStore } from "@/stores/aiChat";

const props = defineProps<{ connectionId: string }>();
const emit = defineEmits<{ close: [] }>();

const route = useRoute();
const store = useAiChatStore();
const st = computed(() => store.state(props.connectionId));
const busy = computed(() => st.value.runState !== "idle");
const providerReady = computed(
  () =>
    store.providersReady && (store.providers.length > 0 || store.globalUsable),
);
const composerDisabled = computed(() => !providerReady.value);
const disabledReason = computed(() => {
  if (!store.providersReady) return "Loading AI settings...";
  if (!providerReady.value) return "No AI provider configured";
  return "";
});
const statusLabel = computed(() => {
  if (st.value.runState === "stopping") return "stopping...";
  if (st.value.runState !== "idle") return "streaming...";
  return "";
});
const showHistory = ref(false);
const root = ref<HTMLElement | null>(null);

// Opening the assistant lands on what needs the user: a pending action
// prompt, else the message box.
function focusEntry(): void {
  const target =
    root.value?.querySelector<HTMLElement>("[data-ai-confirm]") ??
    root.value?.querySelector<HTMLElement>("textarea:not(:disabled)");
  target?.focus({ preventScroll: true });
}

async function resolveConfirm(
  ok: boolean,
  remember = false,
  phrase?: string,
): Promise<void> {
  const fromPrompt = Boolean(
    document.activeElement?.closest("[data-ai-confirm]"),
  );
  store.resolveConfirm(props.connectionId, ok, { remember, phrase });
  if (!fromPrompt) return;
  await nextTick();
  focusEntry();
}

defineExpose({ focusEntry });

function send(text: string): void {
  const workspaceContext = currentWorkspaceContext();
  store.send(props.connectionId, text, workspaceContext);
}
function stop(): void {
  store.stop(props.connectionId);
}
function selectConversation(id: string): void {
  void store.selectConversation(props.connectionId, id);
  showHistory.value = false;
}
function newChat(): void {
  store.newChat(props.connectionId);
  showHistory.value = false;
}
onMounted(() => {
  focusEntry();
  void store.loadProviders();
  void store.loadConversations(props.connectionId);
});

function currentWorkspaceContext(): { query: string } | undefined {
  const queryStart = route.fullPath.indexOf("?");
  if (queryStart < 0) return undefined;
  const hashStart = route.fullPath.indexOf("#", queryStart);
  const rawQuery = route.fullPath.slice(
    queryStart + 1,
    hashStart < 0 ? undefined : hashStart,
  );
  const parts = rawQuery.split("&").filter((part) => {
    const key = part.split("=", 1)[0] ?? "";
    return key !== "vc" && part !== "";
  });
  if (!parts.length) {
    return undefined;
  }
  return { query: `?${parts.join("&")}` };
}
</script>

<template>
  <div ref="root" class="flex h-full min-h-0 flex-col">
    <div
      class="flex min-w-0 items-center gap-2 border-b border-surface-200 px-3 py-2.5 dark:border-surface-800"
    >
      <Button
        text
        rounded
        severity="secondary"
        size="small"
        aria-label="Conversation history"
        :class="showHistory ? 'text-primary-500' : ''"
        @click="showHistory = !showHistory"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'history' }" :size="15" />
      </Button>
      <AppIcon
        :icon="{ type: 'lucide', value: 'sparkles' }"
        :size="16"
        class="hidden shrink-0 text-primary-500 min-[380px]:block"
      />
      <div class="grid min-w-0 flex-1 gap-0.5">
        <span
          class="truncate text-sm font-semibold text-surface-800 dark:text-surface-100"
        >
          Assistant
        </span>
        <span
          v-if="statusLabel"
          class="truncate text-xs text-muted-color"
          aria-live="polite"
        >
          {{ statusLabel }}
        </span>
      </div>
      <AiModelSwitcher
        v-if="store.providers.length || store.globalUsable"
        class="max-w-34 shrink min-[420px]:max-w-44"
        :providers="store.providers"
        :global="store.global"
        :provider-id="st.providerId"
        :disabled="busy"
        @select="(p) => store.setProvider(connectionId, p)"
      />
      <Button
        text
        rounded
        severity="secondary"
        size="small"
        aria-label="New chat"
        :disabled="busy"
        @click="newChat"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'plus' }" :size="15" />
      </Button>
      <Button
        text
        rounded
        severity="secondary"
        size="small"
        aria-label="Close assistant"
        @click="emit('close')"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'x' }" :size="15" />
      </Button>
    </div>

    <div class="relative flex min-h-0 flex-1 overflow-hidden">
      <Transition name="ai-history">
        <AiConversationList
          v-if="showHistory"
          class="absolute inset-0 z-20"
          :conversations="st.conversations"
          :active-id="st.activeId"
          :streaming-id="busy ? st.activeId : null"
          :busy="busy"
          @select="selectConversation"
          @create="newChat"
          @rename="
            (id, title) => store.renameConversation(connectionId, id, title)
          "
          @remove="(id) => store.deleteConversation(connectionId, id)"
          @close="showHistory = false"
        />
      </Transition>

      <div class="flex min-h-0 min-w-0 flex-1 flex-col">
        <AiMessageList
          :key="st.loadSeq"
          :messages="st.messages"
          :current-id="st.current?.id ?? null"
          :streaming="busy"
          :has-more="st.hasMore"
          :loading-older="st.loadingOlder"
          :loading="st.loadingConversation"
          :disabled="composerDisabled"
          @quick-start="send"
          @load-older="store.loadOlder(connectionId)"
          @retry="(id) => store.retry(connectionId, id)"
        >
          <template #footer>
            <p v-if="st.pendingConfirm" class="sr-only">
              Action waiting for approval: {{ st.pendingConfirm.routeId }}
            </p>
            <!-- The conversation log announces the line above; reading the
                 prompt itself would recite every button in it. -->
            <div
              v-if="st.pendingConfirm || st.queue.length"
              aria-live="off"
              class="sticky bottom-0 z-10 -mx-4 flex flex-col gap-3 bg-surface-0/95 px-4 pt-2 backdrop-blur-sm dark:bg-surface-900/95"
            >
              <AiActionConfirm
                v-if="st.pendingConfirm"
                :pending="st.pendingConfirm"
                @approve="
                  (remember, phrase) => resolveConfirm(true, remember, phrase)
                "
                @reject="resolveConfirm(false)"
              />
              <AiQueuedMessages
                :messages="st.queue.map((queued) => queued.text)"
                @remove="(index) => store.dequeue(connectionId, index)"
              />
            </div>
          </template>
        </AiMessageList>
        <AiComposer
          :run-state="st.runState"
          :disabled="composerDisabled"
          :disabled-reason="disabledReason"
          @send="send"
          @stop="stop"
        />
      </div>
    </div>
  </div>
</template>

<style scoped>
.ai-history-enter-active,
.ai-history-leave-active {
  transition:
    opacity 0.18s ease,
    transform 0.18s ease;
}

.ai-history-enter-from,
.ai-history-leave-to {
  opacity: 0;
  transform: translateX(-1.25rem);
}

@media (prefers-reduced-motion: reduce) {
  .ai-history-enter-active,
  .ai-history-leave-active {
    transition: none;
  }

  .ai-history-enter-from,
  .ai-history-leave-to {
    transform: none;
  }
}
</style>
