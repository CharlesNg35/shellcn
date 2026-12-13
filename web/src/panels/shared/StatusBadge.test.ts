import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import StatusBadge from "./StatusBadge.vue";

describe("StatusBadge", () => {
  it("colours a value by its declared severity, case-insensitively", () => {
    const w = mount(StatusBadge, {
      props: { value: "Running", severities: { running: "success" } },
    });
    expect(w.text()).toBe("Running");
    expect(w.attributes("data-p-severity") ?? w.html()).toContain("success");
    expect(w.classes()).toContain("rounded-full");
    expect(w.classes().join(" ")).toContain("bg-emerald-100");
  });

  it("falls back to the neutral tone for unmapped values", () => {
    const w = mount(StatusBadge, { props: { value: "weird" } });
    expect(w.classes().join(" ")).toContain("bg-surface-100");
  });

  it("colours common lifecycle states when the badge declares no map", () => {
    const tone = (value: string, severities?: Record<string, "success">) =>
      mount(StatusBadge, { props: { value, severities } }).classes().join(" ");
    expect(tone("Running")).toContain("bg-emerald-100");
    expect(tone("CrashLoopBackOff")).toContain("bg-rose-100");
    expect(tone("Pending")).toContain("bg-amber-100");
    expect(tone("master")).toContain("bg-surface-100");
    // A declared map is authoritative: its omissions stay neutral.
    expect(tone("failed", { running: "success" })).toContain("bg-surface-100");
  });

  it("renders an empty value as a plain dash, not an empty pill", () => {
    for (const value of ["", null, undefined]) {
      const w = mount(StatusBadge, { props: { value } });
      expect(w.get("[aria-hidden]").text()).toBe("—");
      expect(w.get(".sr-only").text()).toBe("No value");
      expect(w.classes()).not.toContain("rounded-full");
    }
  });

  it("shows a long value whole on hover", () => {
    const long = "CrashLoopBackOff because the readiness probe failed";
    const w = mount(StatusBadge, { props: { value: long } });
    expect(w.attributes("title")).toBe(long);
  });
});
