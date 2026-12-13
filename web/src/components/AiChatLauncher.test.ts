import { describe, it, expect, beforeEach, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { nextTick } from "vue";
import { createPinia, setActivePinia } from "pinia";
import Drawer from "primevue/drawer";
import AiChatLauncher from "./AiChatLauncher.vue";
import { cleanupConnection } from "../stores/connectionCleanup";
import { useAiChatStore } from "../stores/aiChat";
import { RiskLevel } from "../types/projection";

const turnControl = vi.fn();
const addToast = vi.hoisted(() => vi.fn());

vi.mock("primevue/usetoast", () => ({
  useToast: () => ({ add: addToast }),
}));

vi.mock("../api/ai", () => ({
  aiApi: {
    global: vi.fn(async () => ({
      configured: true,
      provider: "Shared AI",
      model: "gpt-4o",
    })),
    list: vi.fn(async () => []),
    turnControl: (...args: unknown[]) => turnControl(...args),
  },
  streamAiTurn: vi.fn(),
  isAbort: vi.fn(() => false),
}));

const CONN = "conn-1";

beforeEach(() => {
  localStorage.clear();
  turnControl.mockClear();
  addToast.mockClear();
  setActivePinia(createPinia());
});

describe("AiChatLauncher", () => {
  it("allows outside close only when the chat is idle without pending confirmation", async () => {
    const wrapper = mount(AiChatLauncher, {
      props: {
        connectionId: CONN,
        connected: true,
      },
    });
    await flushPromises();

    const chat = useAiChatStore();
    const st = chat.state(CONN);
    expect(wrapper.findComponent(Drawer).props("dismissable")).toBe(true);

    st.runState = "streaming";
    await nextTick();
    expect(wrapper.findComponent(Drawer).props("dismissable")).toBe(false);

    st.runState = "idle";
    st.pendingConfirm = {
      toolId: "t1",
      toolName: "delete_file",
      routeId: "files.delete",
      risk: RiskLevel.Destructive,
      destructive: true,
      params: {},
      body: {},
    };
    await nextTick();

    expect(wrapper.findComponent(Drawer).props("dismissable")).toBe(false);
    wrapper.unmount();
  });

  it("stops active assistant work when the connection is cleaned up", async () => {
    const wrapper = mount(AiChatLauncher, {
      props: {
        connectionId: CONN,
        connected: true,
      },
    });
    await flushPromises();

    const chat = useAiChatStore();
    const st = chat.state(CONN);
    st.runState = "streaming";
    st.turnId = "turn-1";
    st.queue = [{ text: "next" }];

    cleanupConnection(CONN);
    await nextTick();

    expect(st.runState).toBe("idle");
    expect(st.turnId).toBe("");
    expect(st.queue).toEqual([]);
    expect(turnControl).toHaveBeenCalledWith(CONN, "turn-1", {
      type: "stop",
    });
    wrapper.unmount();
  });

  it("says once per action when one waits with the drawer closed, and marks the launcher", async () => {
    const wrapper = mount(AiChatLauncher, {
      props: { connectionId: CONN, connected: true },
    });
    await flushPromises();
    const launcher = wrapper.get("button");
    const st = useAiChatStore().state(CONN);
    const pending = (toolId: string) => ({
      toolId,
      toolName: "snippet_create",
      routeId: "ssh.snippet.create",
      risk: RiskLevel.Write,
      destructive: false,
      params: {},
      body: {},
    });

    st.pendingConfirm = pending("t1");
    await nextTick();
    expect(addToast).toHaveBeenCalledTimes(1);
    expect(addToast).toHaveBeenCalledWith(
      expect.objectContaining({
        severity: "warn",
        summary: "Assistant action waiting for approval",
        action: expect.objectContaining({ label: "Open assistant" }),
      }),
    );
    const label = "Open AI assistant, an action is waiting for approval";
    expect(launcher.attributes("aria-label")).toBe(label);
    expect(launcher.attributes("title")).toBe(label);
    expect(wrapper.find('[data-test="ai-awaiting-approval"]').exists()).toBe(
      true,
    );

    await launcher.trigger("click");
    await nextTick();
    expect(launcher.attributes("title")).toBe("AI assistant");
    await launcher.trigger("click");
    await nextTick();
    expect(addToast).toHaveBeenCalledTimes(1);

    st.pendingConfirm = pending("t2");
    await nextTick();
    expect(addToast).toHaveBeenCalledTimes(2);

    const action = addToast.mock.calls[1][0].action as { run: () => void };
    action.run();
    await nextTick();
    expect(wrapper.findComponent(Drawer).props("visible")).toBe(true);
    wrapper.unmount();
  });
});
