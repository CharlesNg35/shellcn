import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import TimelinePanel from "./TimelinePanel.vue";

const fetchPage = vi.hoisted(() => vi.fn());
const watchCalls = vi.hoisted(
  () =>
    [] as {
      ctx: { record?: Record<string, unknown> };
      onEvent: (ev: unknown) => void;
      onResync?: () => void;
      stop: ReturnType<typeof vi.fn>;
    }[],
);

vi.mock("../../api/dataSource", () => ({
  fetchPage,
  watch: (
    _connectionId: string,
    _source: unknown,
    ctx: { record?: Record<string, unknown> },
    onEvent: (ev: unknown) => void,
    opts?: { onResync?: () => void },
  ) => {
    const stop = vi.fn();
    watchCalls.push({ ctx, onEvent, onResync: opts?.onResync, stop });
    return stop;
  },
}));

describe("TimelinePanel", () => {
  beforeEach(() => {
    fetchPage.mockReset();
    watchCalls.length = 0;
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("renders events from configured timeline fields", async () => {
    fetchPage.mockResolvedValue({
      items: [
        {
          at: "2026-06-05T10:00:00Z",
          event: "Started",
          message: "Task entered running state",
          level: "info",
        },
      ],
    });
    const wrapper = mount(TimelinePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "x.events" },
        config: {
          timestampField: "at",
          titleField: "event",
          bodyField: "message",
          severityField: "level",
        },
      },
      global: { stubs: { AppIcon: true } },
    });
    await flushPromises();

    expect(fetchPage).toHaveBeenCalledWith(
      "c1",
      { routeId: "x.events" },
      { resource: undefined },
      { limit: 100 },
    );
    expect(wrapper.text()).toContain("Started");
    expect(wrapper.text()).toContain("Task entered running state");
    expect(wrapper.text()).toContain("info");
  });

  it("keeps the existing timeline visible during background refresh", async () => {
    vi.useFakeTimers();
    let resolveRefresh:
      ((value: { items: Array<Record<string, string>> }) => void) | undefined;
    fetchPage
      .mockResolvedValueOnce({
        items: [
          {
            at: "2026-06-05T10:00:00Z",
            event: "Started",
            message: "Initial event",
          },
        ],
      })
      .mockReturnValueOnce(
        new Promise((resolve) => {
          resolveRefresh = resolve;
        }),
      );

    const wrapper = mount(TimelinePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "x.events" },
        config: {
          timestampField: "at",
          titleField: "event",
          bodyField: "message",
          refreshIntervalMs: 1000,
        },
      },
      global: { stubs: { AppIcon: true } },
    });
    await flushPromises();

    expect(wrapper.find('[data-test="skeleton-list"]').exists()).toBe(false);
    expect(wrapper.text()).toContain("Initial event");

    await vi.advanceTimersByTimeAsync(1000);
    await flushPromises();

    expect(fetchPage).toHaveBeenCalledTimes(2);
    expect(wrapper.find('[data-test="skeleton-list"]').exists()).toBe(false);
    expect(wrapper.text()).toContain("Initial event");

    resolveRefresh?.({
      items: [
        {
          at: "2026-06-05T10:01:00Z",
          event: "Pulled",
          message: "Refreshed event",
        },
      ],
    });
    await flushPromises();

    expect(wrapper.text()).toContain("Refreshed event");
    wrapper.unmount();
  });

  it("reopens the live watch when the panel's record changes", async () => {
    fetchPage.mockResolvedValue({ items: [] });
    const wrapper = mount(TimelinePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "x.events" },
        record: { id: "a" },
        config: { watch: { routeId: "x.events.watch", method: "WS" } },
      },
      global: { stubs: { AppIcon: true } },
    });
    await flushPromises();
    expect(watchCalls).toHaveLength(1);

    await wrapper.setProps({ record: { id: "b" } });
    await flushPromises();
    expect(watchCalls[0].stop).toHaveBeenCalledTimes(1);
    expect(watchCalls).toHaveLength(2);
    expect(watchCalls[1].ctx.record).toEqual({ id: "b" });
    wrapper.unmount();
    expect(watchCalls[1].stop).toHaveBeenCalledTimes(1);
  });

  it("relists when its watch reopens after a drop", async () => {
    fetchPage.mockResolvedValue({ items: [] });
    const wrapper = mount(TimelinePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "x.events" },
        config: { watch: { routeId: "x.events.watch", method: "WS" } },
      },
      global: { stubs: { AppIcon: true } },
    });
    await flushPromises();
    const before = fetchPage.mock.calls.length;

    watchCalls[0].onResync?.();
    await flushPromises();

    expect(fetchPage.mock.calls.length).toBe(before + 1);
    wrapper.unmount();
  });

  it("keeps same-second events with different bodies apart and shows the resource", async () => {
    fetchPage.mockResolvedValue({ items: [] });
    const wrapper = mount(TimelinePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "x.events" },
        config: {
          timestampField: "at",
          titleField: "reason",
          bodyField: "message",
          resourceField: "object",
          watch: { routeId: "x.events.watch", method: "WS" },
        },
      },
      global: { stubs: { AppIcon: true } },
    });
    await flushPromises();
    const at = "2026-06-05T10:00:00Z";
    for (const [object, message] of [
      ["Pod/web-1", "Back-off restarting"],
      ["Pod/web-2", "Back-off restarting"],
      ["Pod/web-2", "Back-off restarting"],
    ]) {
      watchCalls[0].onEvent({
        type: "added",
        resource: { at, reason: "BackOff", object, message },
      });
    }
    await flushPromises();
    const resources = wrapper
      .findAll('[data-test="timeline-resource"]')
      .map((n) => n.text());
    expect(resources.sort()).toEqual(["Pod/web-1", "Pod/web-2"]);
    wrapper.unmount();
  });
});
