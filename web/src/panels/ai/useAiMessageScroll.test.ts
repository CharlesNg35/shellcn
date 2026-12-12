import { describe, it, expect, beforeEach, vi } from "vitest";
import { nextTick, ref, type Ref } from "vue";
import { useAiMessageScroll } from "./useAiMessageScroll";
import type { AiMessage } from "@/stores/aiChat";

const stick = vi.hoisted(() => ({
  scrollRef: { value: null },
  contentRef: { value: null },
  isAtBottom: { value: false },
  isNearBottom: { value: false },
  escapedFromLock: { value: false },
  scrollToBottom: vi.fn(),
  stopScroll: vi.fn(),
}));

const resize = vi.hoisted(() => ({
  cb: null as null | ((entries: { contentRect: { height: number } }[]) => void),
}));

vi.mock("@vueuse/core", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@vueuse/core")>()),
  useResizeObserver: (_el: unknown, cb: typeof resize.cb) => {
    resize.cb = cb;
  },
}));

vi.mock("vue-stick-to-bottom", () => ({
  useStickToBottom: () => stick,
}));

function message(over: Partial<AiMessage> = {}): AiMessage {
  return {
    id: "m1",
    role: "assistant",
    content: "",
    reasoning: "",
    toolCalls: [],
    ...over,
  };
}

async function flushScrollWatchers(): Promise<void> {
  await nextTick();
  await nextTick();
}

function setup(messages: Ref<AiMessage[]> = ref([]), streaming = ref(false)) {
  useAiMessageScroll(messages, streaming);
  return { messages, streaming };
}

describe("useAiMessageScroll", () => {
  beforeEach(() => {
    stick.isAtBottom.value = false;
    stick.isNearBottom.value = false;
    stick.escapedFromLock.value = false;
    stick.scrollToBottom.mockClear();
    stick.stopScroll.mockClear();
  });

  it("does not auto-scroll for assistant messages after the user scrolled up", async () => {
    const { messages } = setup();
    stick.escapedFromLock.value = true;

    messages.value = [message({ id: "a1", role: "assistant", content: "hi" })];
    await flushScrollWatchers();

    expect(stick.scrollToBottom).not.toHaveBeenCalled();
  });

  it("always scrolls to the bottom on send, even after the user scrolled up", async () => {
    const { messages } = setup();
    stick.escapedFromLock.value = true;

    messages.value = [message({ id: "u1", role: "user", content: "hello" })];
    await flushScrollWatchers();

    expect(stick.scrollToBottom).toHaveBeenCalledWith({
      animation: "smooth",
      wait: true,
    });
  });

  it("auto-follows new user messages without disabling user escape", async () => {
    const { messages } = setup();

    messages.value = [message({ id: "u1", role: "user", content: "hello" })];
    await flushScrollWatchers();

    expect(stick.scrollToBottom).toHaveBeenCalledWith({
      animation: "smooth",
      wait: true,
    });
  });

  it("does not follow streaming token updates after manual scroll-up", async () => {
    const messages = ref([
      message({ id: "a1", role: "assistant", content: "a" }),
    ]);
    const streaming = ref(true);
    setup(messages, streaming);
    await flushScrollWatchers();
    stick.scrollToBottom.mockClear();
    stick.isNearBottom.value = true;
    stick.escapedFromLock.value = true;

    messages.value = [
      message({ id: "a1", role: "assistant", content: "answer" }),
    ];
    await flushScrollWatchers();

    expect(stick.scrollToBottom).not.toHaveBeenCalled();
  });
  it("does not jump to the bottom when older history is prepended", async () => {
    const messages = ref([
      message({ id: "u2", role: "user", content: "recent" }),
      message({ id: "a2", role: "assistant", content: "reply" }),
    ]);
    setup(messages);
    await flushScrollWatchers();
    stick.scrollToBottom.mockClear();
    stick.escapedFromLock.value = true;

    messages.value = [
      message({ id: "u1", role: "user", content: "old" }),
      message({ id: "a1", role: "assistant", content: "old reply" }),
      ...messages.value,
    ];
    await flushScrollWatchers();

    expect(stick.scrollToBottom).not.toHaveBeenCalled();
  });

  it("stays pinned to the bottom when the viewport shrinks", () => {
    setup(ref([message()]));
    stick.isAtBottom.value = true;
    stick.escapedFromLock.value = false;
    resize.cb!([{ contentRect: { height: 600 } }]);
    stick.scrollToBottom.mockClear();
    resize.cb!([{ contentRect: { height: 400 } }]);
    expect(stick.scrollToBottom).toHaveBeenCalledWith("instant");

    stick.scrollToBottom.mockClear();
    stick.escapedFromLock.value = true;
    resize.cb!([{ contentRect: { height: 300 } }]);
    expect(stick.scrollToBottom).not.toHaveBeenCalled();
  });

  it("restores the distance from the bottom after content grows above", () => {
    const scroll = useAiMessageScroll(ref([]), ref(false));
    const el = { scrollHeight: 1000, scrollTop: 0 } as HTMLElement;
    scroll.scrollRef.value = el;

    scroll.holdPosition();
    (el as { scrollHeight: number }).scrollHeight = 1600;
    scroll.restorePosition();
    expect(el.scrollTop).toBe(600);

    scroll.restorePosition();
    expect(el.scrollTop).toBe(600);
  });
});
