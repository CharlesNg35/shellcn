import { mount } from "@vue/test-utils";
import { describe, expect, it } from "vitest";
import AiMessage from "./AiMessage.vue";
import type { AiMessage as ChatMessage } from "@/stores/aiChat";

function message(content: string): ChatMessage {
  return {
    id: "m1",
    role: "assistant",
    content,
    reasoning: "",
    toolCalls: [],
  };
}

function bubbleClasses(content: string): string[] {
  const wrapper = mount(AiMessage, {
    props: { message: message(content), streaming: false },
    global: {
      stubs: {
        AiMarkdown: true,
        AiReasoning: true,
        AiToolBadges: true,
        AppIcon: true,
        Button: true,
        Message: true,
      },
    },
  });

  return wrapper.find('[data-role="assistant"] > div').classes();
}

describe("AiMessage", () => {
  function withButtons(props: Record<string, unknown>) {
    return mount(AiMessage, {
      props: props as never,
      global: {
        stubs: {
          AiMarkdown: true,
          AiReasoning: true,
          AiToolBadges: true,
          AppIcon: true,
          Message: true,
          Button: {
            props: ["label", "ariaLabel"],
            emits: ["click"],
            template:
              '<button :aria-label="ariaLabel" @click="$emit(\'click\')">{{ label }}</button>',
          },
        },
      },
    });
  }

  it("offers to regenerate the last finished answer", async () => {
    const wrapper = withButtons({
      message: message("done"),
      streaming: false,
      canRetry: true,
    });
    const regenerate = wrapper.find('button[aria-label="Regenerate answer"]');
    expect(regenerate.exists()).toBe(true);
    await regenerate.trigger("click");
    expect(wrapper.emitted("retry")).toHaveLength(1);
  });

  it("does not offer to regenerate older or streaming answers", () => {
    for (const props of [
      { message: message("old"), streaming: false, canRetry: false },
      { message: message("live"), streaming: true, canRetry: true },
    ]) {
      const wrapper = withButtons(props);
      expect(
        wrapper.find('button[aria-label="Regenerate answer"]').exists(),
      ).toBe(false);
    }
  });

  it("keeps the latest answer's actions in view and hides older ones until hover", () => {
    const actions = (latest: boolean) =>
      withButtons({ message: message("x"), streaming: false, latest })
        .find('[data-test="message-actions"]')
        .classes()
        .join(" ");
    expect(actions(true)).not.toContain("opacity-0");
    expect(actions(false)).toContain("opacity-0");
  });

  it("marks a stopped answer and offers retry", async () => {
    const wrapper = mount(AiMessage, {
      props: {
        message: { ...message("partial"), stopped: true },
        streaming: false,
        canRetry: true,
      },
      global: {
        stubs: {
          AiMarkdown: true,
          AiReasoning: true,
          AiToolBadges: true,
          AppIcon: true,
          Message: true,
          Button: {
            props: ["label"],
            emits: ["click"],
            template: "<button @click=\"$emit('click')\">{{ label }}</button>",
          },
        },
      },
    });
    expect(wrapper.text()).toContain("Stopped before the answer finished.");
    const retry = wrapper.findAll("button").find((b) => b.text() === "Retry");
    await retry!.trigger("click");
    expect(wrapper.emitted("retry")).toHaveLength(1);
  });

  it("caps assistant width but lets bubbles hug their content", () => {
    const tableClasses = bubbleClasses(
      [
        "| Point | Teaching | References |",
        "| --- | --- | --- |",
        "| A | B | C |",
      ].join("\n"),
    );
    expect(tableClasses).toContain("max-w-[88%]");
    expect(tableClasses).not.toContain("w-[88%]");

    const shortClasses = bubbleClasses("Short answer.");
    expect(shortClasses).toContain("max-w-[88%]");
    expect(shortClasses).not.toContain("w-[88%]");
  });

  it("renders streaming assistant content through markdown", () => {
    const wrapper = mount(AiMessage, {
      props: {
        message: message("**Live** response"),
        streaming: true,
      },
      global: {
        stubs: {
          AiMarkdown: {
            props: ["source"],
            template: '<div data-testid="markdown">{{ source }}</div>',
          },
          AiReasoning: true,
          AiToolBadges: true,
          AppIcon: true,
          Button: true,
          Message: true,
        },
      },
    });

    expect(wrapper.find('[data-testid="markdown"]').exists()).toBe(true);
    expect(wrapper.text()).toContain("**Live** response");
  });
});
