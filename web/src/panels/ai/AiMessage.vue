<script setup lang="ts">
import { computed, ref } from "vue";
import AiMarkdown from "./AiMarkdown.vue";
import AiToolBadges from "./AiToolBadges.vue";
import AiReasoning from "./AiReasoning.vue";
import AppIcon from "@/components/AppIcon.vue";
import Button from "primevue/button";
import Message from "primevue/message";
import type { AiMessage } from "@/stores/aiChat";

const props = defineProps<{
  message: AiMessage;
  streaming: boolean;
  canRetry?: boolean;
  // latest keeps the answer's actions in view; older answers reveal them on
  // hover or focus.
  latest?: boolean;
}>();
const emit = defineEmits<{ retry: [] }>();
const isUser = () => props.message.role === "user";
const cornerButton =
  "size-7 p-0 text-surface-400 hover:text-surface-700 dark:hover:text-surface-100";
// A failed or stopped answer offers Retry next to its notice instead.
const canRegenerate = computed(
  () =>
    Boolean(props.canRetry) &&
    !props.streaming &&
    !props.message.error &&
    !props.message.stopped,
);

const copied = ref(false);
async function copy(): Promise<void> {
  try {
    await navigator.clipboard.writeText(props.message.content);
    copied.value = true;
    setTimeout(() => (copied.value = false), 1500);
  } catch {
    // clipboard unavailable; ignore
  }
}
</script>

<template>
  <div
    class="group flex gap-2"
    :class="isUser() ? 'justify-end' : 'justify-start'"
    :data-role="message.role"
  >
    <span
      v-if="!isUser()"
      class="mt-1 flex h-6 w-6 shrink-0 items-center justify-center rounded-full border border-primary-200 bg-primary-50 text-primary-600 dark:border-primary-900/70 dark:bg-primary-500/10 dark:text-primary-300"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'sparkles' }" :size="13" />
    </span>
    <div
      class="relative min-w-0 px-3 py-2 text-sm shadow-sm"
      :class="
        isUser()
          ? 'max-w-[82%] rounded-2xl rounded-br-md bg-primary-600 text-white'
          : 'max-w-[88%] rounded-2xl rounded-tl-md border border-surface-200 bg-surface-0 text-surface-800 dark:border-surface-800 dark:bg-surface-900 dark:text-surface-100'
      "
    >
      <p v-if="isUser()" class="wrap-break-word whitespace-pre-wrap">
        {{ message.content }}
      </p>

      <template v-else>
        <AiReasoning v-if="message.reasoning" :reasoning="message.reasoning" />
        <AiToolBadges :calls="message.toolCalls" />
        <AiMarkdown
          v-if="message.content"
          :source="message.content"
          :streaming="streaming"
        />
        <span
          v-if="streaming && !message.content"
          class="inline-flex items-center gap-1 text-xs text-surface-400"
          aria-live="polite"
        >
          <span
            class="h-1.5 w-1.5 animate-pulse rounded-full bg-surface-400 motion-reduce:animate-none"
          />
          Thinking…
        </span>
        <p
          v-if="message.truncated"
          class="mt-1 text-xs text-amber-600 dark:text-amber-400"
        >
          Response was capped at the output limit.
        </p>
        <p
          v-if="message.stopped && !streaming"
          class="mt-1 flex items-center gap-2 text-xs text-surface-500 dark:text-surface-400"
        >
          Stopped before the answer finished.
          <Button
            v-if="canRetry"
            type="button"
            size="small"
            variant="link"
            label="Retry"
            class="p-0 text-xs"
            @click="emit('retry')"
          />
        </p>
        <Message
          v-if="message.error"
          severity="error"
          variant="simple"
          size="small"
          class="mt-1"
        >
          <span class="flex flex-wrap items-center gap-2">
            {{ message.error }}
            <Button
              v-if="canRetry && !streaming"
              type="button"
              size="small"
              variant="link"
              label="Retry"
              class="p-0"
              @click="emit('retry')"
            />
          </span>
        </Message>
        <div
          v-if="message.content && !streaming"
          class="mt-1 -mb-1 -ml-1.5 flex items-center transition-opacity group-focus-within:opacity-100 motion-reduce:transition-none"
          :class="
            latest
              ? ''
              : '[@media(hover:hover)]:opacity-0 [@media(hover:hover)]:group-hover:opacity-100'
          "
          data-test="message-actions"
        >
          <Button
            v-if="canRegenerate"
            v-tooltip.top="'Regenerate'"
            type="button"
            text
            rounded
            severity="secondary"
            size="small"
            :class="cornerButton"
            aria-label="Regenerate answer"
            @click="emit('retry')"
          >
            <AppIcon
              :icon="{ type: 'lucide', value: 'refresh-cw' }"
              :size="13"
            />
          </Button>
          <Button
            type="button"
            text
            rounded
            severity="secondary"
            size="small"
            :class="cornerButton"
            :aria-label="copied ? 'Copied' : 'Copy message'"
            @click="copy"
          >
            <AppIcon
              :icon="{ type: 'lucide', value: copied ? 'check' : 'copy' }"
              :size="13"
            />
          </Button>
        </div>
      </template>
    </div>
  </div>
</template>
