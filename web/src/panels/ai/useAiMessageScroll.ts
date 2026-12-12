import { useResizeObserver } from "@vueuse/core";
import { computed, watch, type Ref } from "vue";
import { useStickToBottom } from "vue-stick-to-bottom";
import type { AiMessage } from "@/stores/aiChat";

export function useAiMessageScroll(
  messages: Ref<AiMessage[]>,
  streaming: Ref<boolean>,
) {
  const {
    scrollRef,
    contentRef,
    isAtBottom,
    isNearBottom,
    escapedFromLock,
    scrollToBottom,
    stopScroll,
  } = useStickToBottom({
    initial: "instant",
    resize: { damping: 0.7, stiffness: 0.05, mass: 1.25 },
  });

  const lastMessage = computed(() => messages.value.at(-1));
  const showScrollToLatest = computed(
    () => messages.value.length > 0 && !isAtBottom.value,
  );

  function jumpToBottom(): void {
    void scrollToBottom({ animation: "smooth", ignoreEscapes: true });
  }

  // Prepending older history must not look like new messages arriving.
  watch(
    () => [messages.value.length, lastMessage.value?.id] as const,
    ([count, lastId], [prev, prevLastId]) => {
      if (count <= prev || lastId === prevLastId) return;
      const from = messages.value.findIndex((m) => m.id === prevLastId);
      const added = messages.value.slice(from + 1);
      // Sending is deliberate intent to see the reply, so it always returns to
      // the bottom (and re-engages the lock); appends only follow when already
      // near the bottom and the user hasn't scrolled away.
      const sentByUser = added.some((m) => m.role === "user");
      if (sentByUser || (!escapedFromLock.value && isNearBottom.value)) {
        void scrollToBottom({ animation: "smooth", wait: true });
      }
    },
    { flush: "post" },
  );

  watch(
    () => lastMessage.value?.content.length ?? 0,
    (length, prev) => {
      if (
        !streaming.value ||
        length === prev ||
        escapedFromLock.value ||
        !isNearBottom.value
      ) {
        return;
      }
      void scrollToBottom({
        preserveScrollPosition: true,
        duration: 80,
      });
    },
    { flush: "post" },
  );

  watch(
    () => lastMessage.value?.id ?? null,
    () => {
      if (messages.value.length === 0) {
        stopScroll();
        return;
      }
      if (!escapedFromLock.value && isNearBottom.value) {
        void scrollToBottom("instant");
      }
    },
  );

  // The library follows content growth only; a shrinking viewport (window
  // resize, composer growing) would otherwise leave the latest line hidden.
  let lastHeight = 0;
  useResizeObserver(scrollRef, ([entry]) => {
    const height = entry.contentRect.height;
    const shrank = height < lastHeight;
    lastHeight = height;
    if (shrank && isAtBottom.value && !escapedFromLock.value) {
      void scrollToBottom("instant");
    }
  });

  // Distance from the bottom, held while older content is inserted above.
  let held: number | null = null;

  function holdPosition(): void {
    const el = scrollRef.value;
    held = el ? el.scrollHeight - el.scrollTop : null;
  }

  function restorePosition(): void {
    const el = scrollRef.value;
    if (el && held !== null) el.scrollTop = el.scrollHeight - held;
    held = null;
  }

  return {
    holdPosition,
    restorePosition,
    scrollRef,
    contentRef,
    showScrollToLatest,
    jumpToBottom,
  };
}
