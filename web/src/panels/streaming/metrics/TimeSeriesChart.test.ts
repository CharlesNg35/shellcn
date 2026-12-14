import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import TimeSeriesChart, { type ChartLine } from "./TimeSeriesChart.vue";

function nameOf(
  title: string,
  lines: ChartLine[],
  y: Record<string, number[]>,
) {
  const w = mount(TimeSeriesChart, {
    props: {
      title,
      unit: "%",
      lines,
      data: { x: [1, 2], y },
      from: 1000,
      to: 2000,
      syncKey: "t",
    },
  });
  return w.get('[role="img"]').attributes("aria-label");
}

const cpu = (label = "CPU"): ChartLine => ({
  key: "cpu",
  label,
  color: "#3b82f6",
  warnAt: 80,
  criticalAt: 90,
});

describe("TimeSeriesChart accessible name", () => {
  it("does not repeat the title for a lone series named after it", () => {
    expect(nameOf("CPU", [cpu()], { cpu: [10, 20] })).toBe("CPU. 20%");
  });

  it("names each series when the chart has several", () => {
    const name = nameOf(
      "Load",
      [cpu(), { key: "mem", label: "Memory", color: "#10b981" }],
      { cpu: [10, 20], mem: [30, 40] },
    );
    expect(name).toBe("Load. CPU: 20%; Memory: 40%");
  });

  it.each([
    [85, "CPU. 85%, past the warning threshold"],
    [95, "CPU. 95%, past the critical threshold"],
  ])("says when the latest value %d is past a threshold", (v, want) => {
    expect(nameOf("CPU", [cpu()], { cpu: [10, v] })).toBe(want);
  });
});
