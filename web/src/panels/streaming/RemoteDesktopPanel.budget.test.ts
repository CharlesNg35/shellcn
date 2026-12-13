/* eslint-disable vue/one-component-per-file */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { defineComponent, h, KeepAlive, nextTick, ref } from "vue";

const recording = ref(false);
const disconnects = vi.fn();

vi.mock("@/composables/useDesktopRecorder", () => ({
  desktopRecordingSupported: () => true,
  useDesktopRecorder: () => ({
    recording,
    failed: ref(false),
    start: vi.fn(async () => true),
    stop: vi.fn(async () => {
      recording.value = false;
    }),
    dispose: vi.fn(),
  }),
}));

vi.mock("@/api/dataSource", async (original) => ({
  ...(await original<typeof import("@/api/dataSource")>()),
  prepareStream: vi.fn(async () => ({ key: "k", url: "ws://test/desktop" })),
}));

vi.mock("./remoteDesktop/connect", () => ({
  preloadRemoteDesktop: vi.fn(),
  connectRemoteDesktop: vi.fn(async () => ({
    disconnect: disconnects,
    setPaused: vi.fn(),
  })),
}));

import RemoteDesktopPanel from "./RemoteDesktopPanel.vue";
import { useLiveBudgetStore } from "@/stores/liveBudget";

function hostWith(shown: ReturnType<typeof ref<boolean>>) {
  const Other = defineComponent({ render: () => h("p", "other") });
  return defineComponent({
    setup() {
      return () =>
        h(KeepAlive, null, {
          default: () =>
            shown.value
              ? h(RemoteDesktopPanel, {
                  connectionId: "c1",
                  source: { routeId: "vnc.display", method: "WS" },
                })
              : h(Other),
        });
    },
  });
}

describe("remote desktop live budget", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    localStorage.clear();
    recording.value = false;
    disconnects.mockClear();
  });
  afterEach(() => vi.clearAllMocks());

  async function hiddenDesktop(): Promise<void> {
    const shown = ref(true);
    mount(hostWith(shown), { attachTo: document.body });
    await flushPromises();
    shown.value = false;
    await nextTick();
  }

  it("never evicts a hidden desktop while it records", async () => {
    const budget = useLiveBudgetStore();
    budget.limit = 2;
    await hiddenDesktop();
    recording.value = true;
    await nextTick();

    budget.register("a", { title: "A", evict: vi.fn() });
    budget.register("b", { title: "B", evict: vi.fn() });

    expect(disconnects).not.toHaveBeenCalled();
    expect(budget.has("a")).toBe(false);
  });

  it("evicts a hidden desktop that is not recording", async () => {
    const budget = useLiveBudgetStore();
    budget.limit = 2;
    await hiddenDesktop();

    budget.register("a", { title: "A", evict: vi.fn() });
    budget.register("b", { title: "B", evict: vi.fn() });

    expect(disconnects).toHaveBeenCalledTimes(1);
  });
});
