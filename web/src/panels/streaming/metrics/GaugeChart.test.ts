import { describe, it, expect } from "vitest";
import { mount } from "@vue/test-utils";
import GaugeChart from "./GaugeChart.vue";

function mountGauge(props: {
  label: string;
  value: number | null;
  max?: number;
  unit?: string;
  colorIndex?: number;
  warnAt?: number;
  criticalAt?: number;
  lowerIsWorse?: boolean;
}) {
  return mount(GaugeChart, { props, global: { stubs: { Chart: true } } });
}

describe("GaugeChart", () => {
  it("draws its arcs as strokes in theme tokens, never as filled shapes", () => {
    const w = mountGauge({ label: "CPU", value: 40 });
    const [range, value] = w.findAll("svg path");
    for (const arc of [range, value]) {
      expect(arc.classes()).toContain("fill-none");
    }
    expect(range.attributes("stroke")).toBe("var(--p-knob-range-background)");
    expect(value.attributes("stroke")).toMatch(/^#|^rgb|^var\(/);
  });

  it("shows a rounded percentage of max", () => {
    const w = mountGauge({ label: "CPU", value: 42.6, max: 100, unit: "%" });
    expect(w.text()).toContain("43");
    expect(w.text()).toContain("%");
    expect(w.text()).toContain("CPU");
  });

  it("shows the raw value + unit for non-percentage gauges", () => {
    const w = mountGauge({ label: "Memory", value: 6, max: 16, unit: "GiB" });
    expect(w.text()).toContain("6");
    expect(w.text()).toContain("GiB");
  });

  it("renders a dash when there is no value yet", () => {
    const w = mountGauge({ label: "CPU", value: null });
    expect(w.text()).toContain("—");
  });

  it("formats byte gauges with their unit", () => {
    const w = mountGauge({
      label: "Memory",
      value: 1536,
      max: 4096,
      unit: "bytes",
    });
    expect(w.text()).toContain("1.5 KiB");
  });

  it("flags values past the warning and critical thresholds", () => {
    const calm = mountGauge({
      label: "CPU",
      value: 50,
      unit: "%",
      warnAt: 80,
      criticalAt: 95,
    });
    expect(calm.find('[data-test="gauge-level"]').exists()).toBe(false);
    const warn = mountGauge({
      label: "CPU",
      value: 85,
      unit: "%",
      warnAt: 80,
      criticalAt: 95,
    });
    expect(warn.get('[data-test="gauge-level"]').text()).toBe("High");
    const crit = mountGauge({
      label: "CPU",
      value: 97,
      unit: "%",
      warnAt: 80,
      criticalAt: 95,
    });
    expect(crit.get('[data-test="gauge-level"]').text()).toBe("Critical");
  });

  it("says Low when a falling value is the bad one", () => {
    const low = mountGauge({
      label: "Free space",
      value: 12,
      unit: "%",
      warnAt: 20,
      criticalAt: 5,
      lowerIsWorse: true,
    });
    expect(low.get('[data-test="gauge-level"]').text()).toBe("Low");
    const fine = mountGauge({
      label: "Free space",
      value: 60,
      unit: "%",
      warnAt: 20,
      criticalAt: 5,
      lowerIsWorse: true,
    });
    expect(fine.find('[data-test="gauge-level"]').exists()).toBe(false);
  });

  it("treats a threshold of 0 as set", () => {
    const empty = mountGauge({
      label: "Healthy replicas",
      value: 0,
      unit: "%",
      warnAt: 50,
      criticalAt: 0,
      lowerIsWorse: true,
    });
    expect(empty.get('[data-test="gauge-level"]').text()).toBe("Critical");
  });
});
