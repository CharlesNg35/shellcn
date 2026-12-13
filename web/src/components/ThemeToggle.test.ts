import { beforeEach, describe, expect, it } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { nextTick } from "vue";
import ThemeToggle from "./ThemeToggle.vue";
import { useTheme } from "../composables/useTheme";

beforeEach(() => {
  useTheme().set("system");
  document.body.innerHTML = "";
});

describe("ThemeToggle", () => {
  it("always renders exactly one visible icon across rapid mode changes", async () => {
    const wrapper = mount(ThemeToggle, { attachTo: document.body });
    const theme = useTheme();
    for (const mode of ["dark", "light", "dark", "system", "light"] as const) {
      theme.set(mode);
      await nextTick();
    }
    await flushPromises();
    const icons = wrapper.findAll("[data-theme-icon]");
    expect(icons).toHaveLength(1);
    expect(icons[0]!.attributes("data-theme-icon")).toBe("sun");
    expect(icons[0]!.classes().join(" ")).not.toMatch(/scale-0|opacity-0/);
    wrapper.unmount();
  });

  it("labels the button with the current mode and opens a menu of modes", async () => {
    const wrapper = mount(ThemeToggle, { attachTo: document.body });
    const button = wrapper.get("[data-test='theme-toggle']");
    expect(button.attributes("aria-label")).toBe("Theme: System");
    expect(button.attributes("aria-haspopup")).toBe("menu");

    await button.trigger("click");
    await flushPromises();
    const options = document.querySelectorAll("[data-theme-option]");
    expect(
      [...options].map((o) => o.getAttribute("data-theme-option")),
    ).toEqual(["light", "dark", "system"]);
    const selected = document.querySelector('[aria-label="System, selected"]');
    expect(selected).not.toBeNull();

    (
      document.querySelector('[data-theme-option="dark"]') as HTMLElement
    ).click();
    await flushPromises();
    expect(useTheme().mode.value).toBe("dark");
    expect(button.attributes("aria-label")).toBe("Theme: Dark");
    wrapper.unmount();
  });
});
