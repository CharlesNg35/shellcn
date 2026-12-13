import { describe, it, expect, beforeEach, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { defineComponent, h, ref } from "vue";
import { createPinia, setActivePinia } from "pinia";
import MetricsPanel from "./MetricsPanel.vue";
import type { ChartSeries } from "./metrics/seriesBuffer";
import { nextAnimationFrame } from "@/test/animationFrame";

const streamStatus = ref("open");
vi.mock("@/composables/useStream", () => ({
  useStream: () => ({
    status: streamStatus,
    error: ref(null),
    reconnect: async () => undefined,
  }),
}));

beforeEach(() => {
  setActivePinia(createPinia());
  streamStatus.value = "open";
});

const stubs = {
  StreamStatusBar: true,
  StatCard: { template: '<div class="stat" />' },
  GaugeChart: { template: '<div class="gauge" />' },
  SeriesChart: { template: '<div class="series" />' },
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
    let received: ChartSeries[] = [];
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
          SeriesChart: defineComponent({
            props: {
              series: { type: Array, default: () => [] },
              from: { type: Number, default: 0 },
              to: { type: Number, default: 0 },
            },
            setup(props) {
              return () => {
                received = props.series as ChartSeries[];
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

    expect(received.map((s) => [s.label, s.unit, s.warnAt])).toEqual([
      ["Net in", "bytes/s", 1e6],
      ["CPU", "%", undefined],
    ]);
    expect(received[0].data).toEqual([
      { x: 1765000001000, y: 2048 },
      { x: 1765000002000, y: 4096 },
      { x: 1765000003000, y: null },
    ]);
    expect(received[1].data.map((p) => p.y)).toEqual([null, 12, null]);
    expect(w.text()).toContain("agent down");
  });

  it("leaves the reason to the status bar once the stream has dropped", async () => {
    const w = mountPanel({ series: [{ key: "cpu", label: "CPU" }] });
    const vm = w.vm as unknown as { onFrame: (raw: string) => void };
    vm.onFrame(
      '{"ts":1765000003000,"metricsAvailable":false,"message":"the agent for this connection is offline"}',
    );
    await flushPromises();
    expect(w.text()).toContain("the agent for this connection is offline");

    streamStatus.value = "error";
    await flushPromises();
    expect(w.text()).not.toContain("the agent for this connection is offline");
  });
});
