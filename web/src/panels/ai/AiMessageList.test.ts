import { mount } from "@vue/test-utils";
import { describe, expect, it, vi } from "vitest";
import AiMessageList from "./AiMessageList.vue";
import type { AiMessage } from "@/stores/aiChat";

vi.mock("vue-stick-to-bottom", async () => {
  const { ref } = await import("vue");
  return {
    useStickToBottom: () => ({
      scrollRef: ref(null),
      contentRef: ref(null),
      isAtBottom: ref(true),
      isNearBottom: ref(true),
      escapedFromLock: ref(false),
      scrollToBottom: vi.fn(),
      stopScroll: vi.fn(),
    }),
  };
});

function messages(count: number, offset = 0): AiMessage[] {
  return Array.from({ length: count }, (_, i) => ({
    id: `m${i + offset}`,
    role: i % 2 ? "assistant" : "user",
    content: `message ${i + offset}`,
    reasoning: "",
    toolCalls: [],
  }));
}

function mountList(list: AiMessage[], hasMore = false) {
  return mount(AiMessageList, {
    props: {
      messages: list,
      currentId: null,
      streaming: false,
      hasMore,
      loadingOlder: false,
    },
    global: {
      stubs: {
        AiMessageItem: {
          props: ["message"],
          template: '<div class="msg">{{ message.id }}</div>',
        },
        AppIcon: true,
        TransitionGroup: { template: "<div><slot /></div>" },
      },
    },
  });
}

function earlierButton(wrapper: ReturnType<typeof mountList>) {
  return wrapper
    .findAll("button")
    .find((b) => b.text().includes("Show earlier messages"));
}

describe("AiMessageList", () => {
  it("renders only the most recent window of a long conversation", async () => {
    const wrapper = mountList(messages(200));
    let rendered = wrapper.findAll(".msg");
    expect(rendered).toHaveLength(60);
    expect(rendered.at(-1)?.text()).toBe("m199");

    await earlierButton(wrapper)!.trigger("click");
    rendered = wrapper.findAll(".msg");
    expect(rendered).toHaveLength(100);
    expect(rendered[0].text()).toBe("m100");
  });

  it("asks the store for older pages once everything loaded is shown", async () => {
    const wrapper = mountList(messages(10), true);
    expect(wrapper.findAll(".msg")).toHaveLength(10);
    await earlierButton(wrapper)!.trigger("click");
    expect(wrapper.emitted("loadOlder")).toHaveLength(1);

    await wrapper.setProps({
      messages: [...messages(70, 1000), ...messages(10)],
    });
    expect(wrapper.findAll(".msg")).toHaveLength(80);
  });

  it("keeps the window bounded as new messages stream in", async () => {
    const list = messages(60);
    const wrapper = mountList(list);
    await wrapper.setProps({ messages: [...list, ...messages(5, 60)] });
    const rendered = wrapper.findAll(".msg");
    expect(rendered).toHaveLength(60);
    expect(rendered.at(-1)?.text()).toBe("m64");
  });
});
