/* eslint-disable vue/one-component-per-file */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h, KeepAlive, nextTick, provide, ref } from "vue";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { STREAM_RELOAD, useStream } from "./useStream";
import { useStreamChannelsStore } from "@/stores/streamChannels";
import { useLiveBudgetStore } from "@/stores/liveBudget";
import { STREAM_CHANNEL_RELEASE_GRACE_MS } from "@/stores/sessionLimits";

const tickets = vi.hoisted(() => ({
  pending: [] as Array<() => void>,
  deferred: false,
  minted: 0,
}));

vi.mock("../api/dataSource", () => ({
  channelKey: (connectionId: string, source: { routeId: string }) =>
    `${connectionId}:${source.routeId}`,
  prepareStream: (connectionId: string, source: { routeId: string }) => {
    tickets.minted += 1;
    const handle = {
      key: `${connectionId}:${source.routeId}`,
      url: `ws://test/${source.routeId}?t=${tickets.minted}`,
    };
    if (!tickets.deferred) return Promise.resolve(handle);
    return new Promise((resolve) =>
      tickets.pending.push(() => resolve(handle)),
    );
  },
}));

class FakeWS {
  static instances: FakeWS[] = [];
  readyState = 0;
  closed = false;
  private handlers: Record<string, ((ev: unknown) => void)[]> = {};
  url: string;
  constructor(url: string) {
    this.url = url;
    FakeWS.instances.push(this);
  }
  send(): void {}
  close(): void {
    this.closed = true;
    this.readyState = 3;
  }
  addEventListener(type: string, fn: (ev: unknown) => void): void {
    (this.handlers[type] ??= []).push(fn);
  }
  emit(type: string, ev?: unknown): void {
    if (type === "open") this.readyState = 1;
    for (const fn of this.handlers[type] ?? []) fn(ev);
  }
}

function streamPanel(routeId: string, frames: string[] = []) {
  return defineComponent({
    setup() {
      const stream = useStream("c1", { routeId, method: "WS" }, {}, (data) =>
        frames.push(data),
      );
      return () => h("div", { "data-status": stream.status.value });
    },
  });
}

function open(): FakeWS[] {
  return FakeWS.instances.filter((ws) => !ws.closed);
}

beforeEach(() => {
  localStorage.clear();
  setActivePinia(createPinia());
  vi.stubGlobal("WebSocket", FakeWS);
  FakeWS.instances = [];
  tickets.pending = [];
  tickets.deferred = false;
  tickets.minted = 0;
});

afterEach(() => {
  useStreamChannelsStore().reset();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("useStream lifecycle", () => {
  it("does not open a socket when the panel unmounts while the ticket is pending", async () => {
    tickets.deferred = true;
    const w = mount(streamPanel("x.term"));
    await flushPromises();
    w.unmount();
    tickets.pending.forEach((resolve) => resolve());
    await flushPromises();

    expect(FakeWS.instances).toHaveLength(0);
    expect(useStreamChannelsStore().keys()).toEqual([]);
  });

  it("closes the socket shortly after the panel is destroyed", async () => {
    vi.useFakeTimers();
    const w = mount(streamPanel("x.term"));
    await flushPromises();
    expect(open()).toHaveLength(1);

    w.unmount();
    vi.advanceTimersByTime(STREAM_CHANNEL_RELEASE_GRACE_MS);
    expect(open()).toHaveLength(0);
    expect(useStreamChannelsStore().keys()).toEqual([]);
  });

  it("keeps a KeepAlive-hidden panel connected and resumes without a new ticket", async () => {
    vi.useFakeTimers();
    const which = ref<"a" | "b">("a");
    const A = streamPanel("x.term");
    const B = defineComponent({ render: () => h("p", "other") });
    const w = mount(
      defineComponent({
        setup: () => () =>
          h(KeepAlive, null, {
            default: () => h(which.value === "a" ? A : B),
          }),
      }),
    );
    await flushPromises();
    FakeWS.instances[0].emit("open");
    which.value = "b";
    await nextTick();
    vi.advanceTimersByTime(STREAM_CHANNEL_RELEASE_GRACE_MS * 5);
    which.value = "a";
    await nextTick();

    expect(FakeWS.instances).toHaveLength(1);
    expect(open()).toHaveLength(1);
    expect(tickets.minted).toBe(1);
    w.unmount();
  });

  it("a panel remounted by a reload opens a fresh channel instead of reattaching", async () => {
    const Panel = streamPanel("logs");
    const generation = ref(0);
    const shown = ref(true);
    const Host = defineComponent({
      setup() {
        provide(STREAM_RELOAD, generation);
        return () =>
          shown.value ? h(Panel, { key: generation.value }) : h("div");
      },
    });
    const w = mount(Host);
    await flushPromises();
    expect(tickets.minted).toBe(1);
    FakeWS.instances[0].emit("open");

    generation.value += 1;
    await flushPromises();
    expect(tickets.minted).toBe(2);
    expect(FakeWS.instances[0].closed).toBe(true);
    expect(open()).toHaveLength(1);
    w.unmount();
  });

  it("reconnecting one panel keeps a sibling on the same channel receiving frames", async () => {
    const framesA: string[] = [];
    const framesB: string[] = [];
    let reconnectA: (() => Promise<void>) | undefined;
    const A = defineComponent({
      setup() {
        const s = useStream("c1", { routeId: "x.metrics" }, {}, (d) =>
          framesA.push(d),
        );
        reconnectA = s.reconnect;
        return () => h("div");
      },
    });
    const B = streamPanel("x.metrics", framesB);
    const w = mount(defineComponent({ render: () => [h(A), h(B)] }));
    await flushPromises();
    expect(FakeWS.instances).toHaveLength(1);

    await reconnectA!();
    await flushPromises();
    const fresh = FakeWS.instances.at(-1)!;
    expect(FakeWS.instances[0].closed).toBe(true);
    fresh.emit("open");
    fresh.emit("message", { data: "after" });

    expect(framesA).toEqual(["after"]);
    expect(framesB).toEqual(["after"]);
    w.unmount();
  });

  it("shows an evicted hidden panel as disconnected and reconnects on demand", async () => {
    useLiveBudgetStore().limit = 2;
    const which = ref(0);
    const panels = [streamPanel("x.a"), streamPanel("x.b"), streamPanel("x.c")];
    const w = mount(
      defineComponent({
        setup: () => () =>
          h(KeepAlive, null, { default: () => h(panels[which.value]) }),
      }),
    );
    await flushPromises();
    which.value = 1;
    await flushPromises();
    which.value = 2;
    await flushPromises();

    const store = useStreamChannelsStore();
    expect(store.status("c1:x.a")).toBe("evicted");
    expect(store.status("c1:x.b")).toBe("connecting");
    which.value = 0;
    await flushPromises();
    expect(w.find("[data-status]").attributes("data-status")).toBe("evicted");
    w.unmount();
  });
});
