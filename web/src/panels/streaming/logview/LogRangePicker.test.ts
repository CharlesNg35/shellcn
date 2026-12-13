import { describe, expect, it } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import Select from "primevue/select";
import DatePicker from "primevue/datepicker";
import LogRangePicker from "./LogRangePicker.vue";

function mountPicker(since = "15m", attach = false) {
  const emitted: string[] = [];
  const w = mount(LogRangePicker, {
    attachTo: attach ? document.body : undefined,
    props: {
      showSince: true,
      showTail: true,
      keep: 100_000,
      since,
      tail: "200",
      "onUpdate:since": (v: string) => {
        emitted.push(`since=${v}`);
        void w.setProps({ since: v });
      },
      "onUpdate:tail": (v: string) => {
        emitted.push(`tail=${v}`);
        void w.setProps({ tail: v });
      },
      onChange: () => emitted.push("change"),
    },
  });
  return { w, emitted };
}

function sinceSelect(w: ReturnType<typeof mount>) {
  return w.findAllComponents(Select)[0];
}

describe("LogRangePicker", () => {
  it("opens the time picker on choosing a custom start and reverts when it is dismissed with Escape", async () => {
    const { w, emitted } = mountPicker("15m", true);
    const select = sinceSelect(w);
    select.vm.$emit("update:modelValue", "custom");
    select.vm.$emit("change", { value: "custom" });
    await flushPromises();
    const input = document.getElementById("log-since-custom");
    expect(document.activeElement).toBe(input);
    input!.dispatchEvent(
      new KeyboardEvent("keydown", {
        key: "Escape",
        code: "Escape",
        bubbles: true,
      }),
    );
    await flushPromises();
    expect(emitted).toEqual([]);
    expect(w.findComponent(DatePicker).exists()).toBe(false);
    expect(select.props("modelValue")).toBe("15m");
    w.unmount();
  });

  it("never sends the custom placeholder when the picker closes without a time", async () => {
    const { w, emitted } = mountPicker();
    const select = sinceSelect(w);
    select.vm.$emit("update:modelValue", "custom");
    select.vm.$emit("change", { value: "custom" });
    await w.vm.$nextTick();
    expect(w.findComponent(DatePicker).exists()).toBe(true);
    w.findComponent(DatePicker).vm.$emit("hide");
    await w.vm.$nextTick();
    expect(emitted).toEqual([]);
    expect(w.findComponent(DatePicker).exists()).toBe(false);
    expect(select.props("modelValue")).toBe("15m");
  });

  it("keeps the previous window when tail changes while picking", async () => {
    const { w, emitted } = mountPicker();
    sinceSelect(w).vm.$emit("update:modelValue", "custom");
    sinceSelect(w).vm.$emit("change", { value: "custom" });
    await w.vm.$nextTick();
    const tail = w.findAllComponents(Select)[1];
    tail.vm.$emit("update:modelValue", "500");
    tail.vm.$emit("change", { value: "500" });
    await w.vm.$nextTick();
    expect(emitted).toEqual(["tail=500", "change"]);
    expect(emitted.some((e) => e.includes("custom"))).toBe(false);
    expect(sinceSelect(w).props("modelValue")).toBe("15m");
  });

  it("applies a picked start time as RFC 3339", async () => {
    const { w, emitted } = mountPicker();
    sinceSelect(w).vm.$emit("update:modelValue", "custom");
    sinceSelect(w).vm.$emit("change", { value: "custom" });
    await w.vm.$nextTick();
    const at = new Date("2026-12-13T08:00:00Z");
    const picker = w.findComponent(DatePicker);
    picker.vm.$emit("update:modelValue", at);
    picker.vm.$emit("hide");
    await w.vm.$nextTick();
    expect(emitted).toEqual([`since=${at.toISOString()}`, "change"]);
  });

  it("re-streams on a preset only when it changes the window", async () => {
    const { w, emitted } = mountPicker();
    sinceSelect(w).vm.$emit("update:modelValue", "1h");
    sinceSelect(w).vm.$emit("change", { value: "1h" });
    await w.vm.$nextTick();
    expect(emitted).toEqual(["since=1h", "change"]);
  });
});
