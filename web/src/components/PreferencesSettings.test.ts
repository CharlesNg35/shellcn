import { beforeEach, describe, expect, it } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import PreferencesSettings from "./PreferencesSettings.vue";
import { usePreferencesStore } from "../stores/preferences";
import { useTheme } from "../composables/useTheme";
import { useTerminalPreferences } from "../panels/streaming/terminal/preferences";
import { comboboxesNamedByValue } from "../test/accname";

beforeEach(() => {
  setActivePinia(createPinia());
  usePreferencesStore().reset();
  document.body.innerHTML = "";
});

function optionButton(group: string, label: string) {
  const root = document.querySelector(`[data-test='${group}']`)!;
  return [...root.querySelectorAll("button")].find((b) =>
    b.textContent?.includes(label),
  ) as HTMLButtonElement;
}

describe("PreferencesSettings", () => {
  it("applies theme, density, date format and keymap immediately", async () => {
    const wrapper = mount(PreferencesSettings, { attachTo: document.body });
    const prefs = usePreferencesStore();

    optionButton("pref-theme", "Dark").click();
    optionButton("pref-density", "Compact").click();
    optionButton("pref-date-format", "ISO").click();
    optionButton("pref-keymap", "Vim").click();
    await flushPromises();

    expect(useTheme().mode.value).toBe("dark");
    expect(document.documentElement.classList.contains("dark")).toBe(true);
    expect(prefs.density).toBe("compact");
    expect(prefs.dateFormat).toBe("iso");
    expect(prefs.editorKeymap).toBe("vim");
    expect(wrapper.get("[data-test='pref-date-sample']").text()).toMatch(
      /Example: \d{4}-\d{2}-\d{2}/,
    );
    wrapper.unmount();
  });

  it("names the page size and time zone pickers by their labels", () => {
    const wrapper = mount(PreferencesSettings, { attachTo: document.body });
    expect(document.querySelectorAll('[role="combobox"]').length).toBe(2);
    expect(comboboxesNamedByValue()).toEqual([]);
    wrapper.unmount();
  });

  it("labels each choice group and marks the selected option pressed", () => {
    const wrapper = mount(PreferencesSettings, { attachTo: document.body });
    const group = document.querySelector("[data-test='pref-theme']")!;
    expect(group.getAttribute("aria-labelledby")).toBe("pref-theme-label");
    expect(
      optionButton("pref-theme", "System").getAttribute("aria-pressed"),
    ).toBe("true");
    wrapper.unmount();
  });

  it("sets the terminal font family on change", async () => {
    const wrapper = mount(PreferencesSettings, { attachTo: document.body });
    const input = wrapper.get("[data-test='pref-terminal-font']");
    await input.setValue("Fira Code");
    await input.trigger("change");
    expect(useTerminalPreferences().fontFamily.value).toBe("Fira Code");
    wrapper.unmount();
  });

  it("resets every preference to its default", async () => {
    const prefs = usePreferencesStore();
    prefs.density = "compact";
    prefs.theme = "light";
    const wrapper = mount(PreferencesSettings, { attachTo: document.body });
    await wrapper.get("[data-test='preferences-reset']").trigger("click");
    expect(prefs.density).toBe("comfortable");
    expect(prefs.theme).toBe("system");
    wrapper.unmount();
  });
});
