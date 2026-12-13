import { afterEach, describe, expect, it, vi } from "vitest";
import { defineComponent } from "vue";
import { mount } from "@vue/test-utils";

const Host = defineComponent({
  template: `<button v-tooltip.bottom="'Cluster Shell'" aria-label="Cluster Shell">x</button>`,
});

function tooltip(): Element | null {
  return document.body.querySelector('[data-pc-name="tooltip"]');
}

afterEach(() => {
  vi.useRealTimers();
  document.body.innerHTML = "";
});

describe("KeyboardTooltip", () => {
  it("shows the label on keyboard focus and hides it on blur", async () => {
    vi.useFakeTimers();
    const w = mount(Host, { attachTo: document.body });
    const el = w.element as HTMLElement;
    el.focus();
    await vi.runAllTimersAsync();
    expect(tooltip()?.textContent).toContain("Cluster Shell");
    el.blur();
    await vi.runAllTimersAsync();
    expect(tooltip()).toBeNull();
    w.unmount();
  });

  it("still shows on hover", async () => {
    vi.useFakeTimers();
    const w = mount(Host, { attachTo: document.body });
    w.element.dispatchEvent(new MouseEvent("mouseenter"));
    await vi.runAllTimersAsync();
    expect(tooltip()?.textContent).toContain("Cluster Shell");
    w.unmount();
  });
});
