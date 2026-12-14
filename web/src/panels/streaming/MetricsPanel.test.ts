/* eslint-disable vue/one-component-per-file */
import { describe, it, expect, beforeEach, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { defineComponent, h, ref } from "vue";
import { createPinia, setActivePinia } from "pinia";
import MetricsPanel from "./MetricsPanel.vue";
import type { SeriesWindow } from "./metrics/seriesBuffer";
import type { ChartLine } from "./metrics/TimeSeriesChart.vue";
import { nextAnimationFrame } from "@/test/animationFrame";
import { useConnectionsStore } from "@/stores/connections";
import { ConnectionStatus, type ConnectionSummary } from "@/types/projection";

const streamStatus = ref("open");
const reconnect = vi.fn(async () => undefined);
vi.mock("@/composables/useStream", () => ({
  useStream: () => ({
    status: streamStatus,
    error: ref(null),
    reconnect: () => reconnect(),
  }),
}));

beforeEach(() => {
  setActivePinia(createPinia());
  streamStatus.value = "open";
  reconnect.mockClear();
});

const stubs = {
  StreamStatusBar: true,
  StatCard: { template: '<div class="stat" />' },
  GaugeChart: { template: '<div class="gauge" />' },
  TimeSeriesChart: {
    name: "TimeSeriesChart",
    props: ["data", "hideTitle", "lines"],
    template: '<div class="series" />',
  },
};

function mountPanel(config?: Record<string, unknown>) {
  return mount(MetricsPanel, {
    props: { connectionId: "c1", config },
    global: { stubs },
  });
}

describe("MetricsPanel", () => {
  it("renders nothing plugin-specific without a declared config", () => {
    const w = mountPanel();
    expect(w.findAll(".gauge")).toHaveLength(0);
    expect(w.findAll(".series")).toHaveLength(0);
    expect(w.findAll(".stat")).toHaveLength(0);
    expect(w.text()).toContain("No metrics configured.");
  });

  it("renders usage rows instead of duplicate gauges for the same metric", async () => {
    const w = mountPanel({
      stats: [{ key: "conns", label: "Connections" }],
      gauges: [
        { key: "cpu", label: "CPU", max: 100 },
        { key: "memPct", label: "Memory", max: 100 },
        { key: "disk", label: "Disk", max: 100 },
      ],
      usage: [
        {
          key: "memPct",
          label: "Memory usage",
          type: "percent",
          usage: { percentKey: "memPct" },
        },
      ],
      series: [{ key: "cpu", label: "CPU" }],
    });
    const vm = w.vm as unknown as { onFrame: (raw: string) => void };
    vm.onFrame('{"conns":12,"cpu":42,"memPct":64,"disk":81}');
    await w.vm.$nextTick();

    expect(w.findAll(".stat")).toHaveLength(1);
    expect(w.findAll(".gauge")).toHaveLength(2);
    expect(w.text()).toContain("Memory usage");
    expect(w.findAll(".series")).toHaveLength(1);
  });

  it("renders only the declared section when a single kind is set", async () => {
    const w = mountPanel({ usage: [{ key: "cpu", label: "CPU" }] });
    const vm = w.vm as unknown as { onFrame: (raw: string) => void };
    vm.onFrame('{"cpu":42}');
    await w.vm.$nextTick();

    expect(w.findAll(".stat")).toHaveLength(0);
    expect(w.findAll(".gauge")).toHaveLength(0);
    expect(w.findAll(".series")).toHaveLength(0);
    expect(w.text()).toContain("CPU");
    expect(w.text()).not.toContain("No metrics configured.");
  });

  it("aligns series on sample time with gaps for missing values", async () => {
    const received: {
      title: string;
      lines: ChartLine[];
      data: SeriesWindow;
    }[] = [];
    const w = mount(MetricsPanel, {
      props: {
        connectionId: "c1",
        config: {
          series: [
            { key: "rx", label: "Net in", unit: "bytes/s", warnAt: 1e6 },
            { key: "cpu", label: "CPU", unit: "%" },
          ],
        },
      },
      global: {
        stubs: {
          StreamStatusBar: true,
          StatCard: true,
          GaugeChart: true,
          TimeSeriesChart: defineComponent({
            props: {
              title: { type: String, default: "" },
              lines: { type: Array, default: () => [] },
              data: { type: Object, default: () => ({}) },
            },
            setup(props) {
              return () => {
                received.push({
                  title: props.title,
                  lines: props.lines as ChartLine[],
                  data: props.data as SeriesWindow,
                });
                return h("div", { class: "series" });
              };
            },
          }),
        },
      },
    });

    const vm = w.vm as unknown as { onFrame: (raw: string) => void };
    vm.onFrame('{"ts":1765000001000,"rx":2048}');
    vm.onFrame('{"ts":1765000002000,"rx":4096,"cpu":12}');
    vm.onFrame('{"ts":1765000002000,"rx":1,"cpu":1}');
    vm.onFrame(
      '{"ts":1765000003000,"metricsAvailable":false,"message":"agent down"}',
    );
    await nextAnimationFrame();
    await flushPromises();

    const last = received.slice(-2);
    expect(last.map((c) => [c.title, c.lines.map((l) => l.warnAt)])).toEqual([
      ["Net in", [1e6]],
      ["CPU", [undefined]],
    ]);
    expect(last[0].data).toEqual({
      x: [1765000001000, 1765000002000, 1765000003000],
      y: { rx: [2048, 4096, null], cpu: [null, 12, null] },
    });
    expect(w.text()).toContain("agent down");
  });

  it("charts a partial sample and says what is missing", async () => {
    const w = mountPanel({ stats: [{ key: "cpu", label: "CPU" }] });
    const vm = w.vm as unknown as { onFrame: (raw: string) => void };
    vm.onFrame(
      '{"ts":1765000003000,"cpu":42,"metricsPartial":true,"message":"node b did not answer"}',
    );
    await flushPromises();
    expect(w.findAll(".stat")).toHaveLength(1);
    expect(w.text()).toContain("node b did not answer");

    vm.onFrame('{"ts":1765000004000,"cpu":43}');
    await flushPromises();
    expect(w.text()).not.toContain("node b did not answer");
  });

  it("leaves the reason to the status bar once the stream has dropped", async () => {
    const w = mountPanel({ series: [{ key: "cpu", label: "CPU" }] });
    const vm = w.vm as unknown as { onFrame: (raw: string) => void };
    vm.onFrame(
      '{"ts":1765000003000,"metricsAvailable":false,"message":"The agent for this connection is offline"}',
    );
    await flushPromises();
    expect(w.text()).toContain("The agent for this connection is offline");

    streamStatus.value = "error";
    await flushPromises();
    expect(w.text()).not.toContain("The agent for this connection is offline");
  });

  it("retries at once when the agent comes back instead of waiting out the backoff", async () => {
    const conns = useConnectionsStore();
    const summary = (status?: ConnectionStatus) =>
      ({
        id: "c1",
        name: "box",
        protocol: "ssh",
        transport: "agent",
        status,
      }) as ConnectionSummary;
    conns.connections = [summary(ConnectionStatus.Offline)];
    const w = mountPanel({ series: [{ key: "cpu", label: "CPU" }] });
    const vm = w.vm as unknown as { onFrame: (raw: string) => void };
    vm.onFrame(
      '{"ts":1765000003000,"metricsAvailable":false,"message":"The agent for this connection is offline"}',
    );

    conns.connections = [summary()];
    await flushPromises();
    expect(reconnect).toHaveBeenCalledTimes(1);

    vm.onFrame('{"ts":1765000004000,"cpu":3}');
    conns.connections = [summary(ConnectionStatus.Offline)];
    await flushPromises();
    conns.connections = [summary()];
    await flushPromises();
    expect(reconnect).toHaveBeenCalledTimes(1);
  });

  it("mutes the agent's last values with when they were seen while it is offline", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-12-13T10:00:00Z"));
    const conns = useConnectionsStore();
    const summary = (status?: ConnectionStatus) =>
      ({
        id: "c1",
        name: "box",
        protocol: "ssh",
        transport: "agent",
        status,
      }) as ConnectionSummary;
    conns.connections = [summary()];
    const w = mountPanel({
      usage: [{ key: "cpu", label: "CPU", type: "percent" }],
    });
    const vm = w.vm as unknown as { onFrame: (raw: string) => void };
    vm.onFrame(`{"ts":${Date.now()},"cpu":56.7}`);
    await nextAnimationFrame();
    await flushPromises();
    expect(w.find("[data-stale]").exists()).toBe(false);

    vi.setSystemTime(new Date("2026-12-13T10:02:00Z"));
    conns.connections = [summary(ConnectionStatus.Offline)];
    vm.onFrame(
      `{"ts":${Date.now()},"metricsAvailable":false,"message":"The agent for this connection is offline"}`,
    );
    await nextAnimationFrame();
    await flushPromises();
    expect(w.find("[data-stale]").exists()).toBe(true);
    expect(w.get('[data-test="stale-caption"]').text()).toBe(
      "Last seen 2 minutes ago",
    );
    expect(w.text()).toContain("56.7");

    conns.connections = [summary()];
    await flushPromises();
    expect(w.find("[data-stale]").exists()).toBe(false);
    expect(w.find('[data-test="stale-caption"]').exists()).toBe(false);
    vi.useRealTimers();
  });

  it("opens with the backfilled history and its newest values", async () => {
    const w = mountPanel({
      stats: [{ key: "cpu", label: "CPU", unit: "%" }],
      series: [{ key: "cpu", label: "CPU", unit: "%" }],
    });
    const vm = w.vm as unknown as { onFrame: (raw: string) => void };
    vm.onFrame(
      JSON.stringify({
        backfill: [
          { ts: 1765000001000, cpu: 10 },
          { ts: 1765000002000, cpu: 20 },
        ],
      }),
    );
    await nextAnimationFrame();
    await flushPromises();
    expect(w.findAll(".series")).toHaveLength(1);
    expect(w.findAll(".stat")).toHaveLength(1);
    expect(w.find('[data-test="metrics-collecting"]').text()).toMatch(
      /Collecting… 1s of (1m|5m|15m|1h)/,
    );
  });

  it("draws relative thresholds only once the sample carries their base, and follows it", async () => {
    const w = mountPanel({
      series: [
        {
          key: "used",
          unit: "bytes",
          warnAt: 80,
          criticalAt: 95,
          thresholdOf: "limit",
        },
      ],
    });
    const vm = w.vm as unknown as { onFrame: (raw: string) => void };
    const line = async () => {
      await nextAnimationFrame();
      await flushPromises();
      const chart = w.findComponent({ name: "TimeSeriesChart" });
      return (chart.props("lines") as ChartLine[])[0];
    };
    vm.onFrame('{"ts":1765000001000,"used":10}');
    expect(await line()).not.toHaveProperty("warnAt");
    vm.onFrame('{"ts":1765000002000,"used":10,"limit":1000}');
    expect(await line()).toMatchObject({ warnAt: 800, criticalAt: 950 });
    vm.onFrame('{"ts":1765000003000,"used":10,"limit":2000}');
    expect(await line()).toMatchObject({ warnAt: 1600, criticalAt: 1900 });
  });

  it("skips a sample that carries none of the charted series", async () => {
    const w = mountPanel({
      series: [{ key: "rate", label: "In", unit: "bytes/s" }],
    });
    const vm = w.vm as unknown as { onFrame: (raw: string) => void };
    vm.onFrame('{"ts":1765000001000,"counter":10}');
    vm.onFrame('{"ts":1765000002000,"rate":5}');
    await nextAnimationFrame();
    await flushPromises();
    const chart = w.findComponent({ name: "TimeSeriesChart" });
    expect((chart.props("data") as SeriesWindow).x).toEqual([1765000002000]);
  });

  it("leaves the range picker to a surrounding dashboard and drops a lone chart's title", async () => {
    const { provideSharedMetricsView } = await import("./metrics/metricsRange");
    const Host = defineComponent({
      setup() {
        provideSharedMetricsView();
        return () =>
          h(MetricsPanel, {
            connectionId: "c1",
            config: { series: [{ key: "cpu", label: "CPU", unit: "%" }] },
          });
      },
    });
    const w = mount(Host, { global: { stubs } });
    const vm = w.findComponent(MetricsPanel).vm as unknown as {
      onFrame: (raw: string) => void;
    };
    vm.onFrame('{"ts":1765000001000,"cpu":5}');
    await nextAnimationFrame();
    await flushPromises();
    expect(w.find('[data-test="metrics-range"]').exists()).toBe(false);
    const chart = w.findComponent({ name: "TimeSeriesChart" });
    expect(chart.props("hideTitle")).toBe(true);
  });
});
