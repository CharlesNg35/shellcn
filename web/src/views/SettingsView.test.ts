import { describe, expect, it, vi } from "vitest";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";

vi.mock("vue-router", () => ({
  RouterLink: { template: "<a><slot /></a>" },
}));

import SettingsView from "./SettingsView.vue";

describe("SettingsView", () => {
  it("renders the live-session limit as a styled, described stepper", () => {
    setActivePinia(createPinia());
    const wrapper = mount(SettingsView);
    const input = wrapper.find("input#live-session-budget");

    expect(input.attributes("aria-describedby")).toBe(
      "live-session-budget-help",
    );
    expect(input.classes()).toContain("border");
    expect(wrapper.find('[data-pc-section="incrementbutton"]').exists()).toBe(
      true,
    );
    wrapper.unmount();
  });
});
