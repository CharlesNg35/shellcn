import { describe, expect, it } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import DesktopToolbar from "./DesktopToolbar.vue";

describe("DesktopToolbar", () => {
  it("styles its controls for its always-dark surface in either theme", () => {
    const wrapper = mount(DesktopToolbar, {
      props: {
        ready: true,
        canResize: false,
        syncsClipboard: false,
        rate: null,
        remoteText: "",
        clipboardError: null,
        fullscreen: false,
        scaleMode: "fit",
        quality: "balanced",
        viewOnly: false,
        status: { label: "Connected", tone: "ok" },
      },
    });
    const toolbar = wrapper.get('[aria-label="Remote desktop controls"]');
    expect(toolbar.element.closest(".dark")).not.toBeNull();
    wrapper.unmount();
  });

  it("shows the scaling choices as readable labels", async () => {
    const wrapper = mount(DesktopToolbar, {
      attachTo: document.body,
      props: {
        ready: true,
        canResize: true,
        syncsClipboard: false,
        rate: null,
        remoteText: "",
        clipboardError: null,
        fullscreen: false,
        scaleMode: "fit",
        quality: "balanced",
        viewOnly: false,
        status: { label: "Connected", tone: "ok" },
      },
    });
    await wrapper.get('[aria-label="Display settings"]').trigger("click");
    await flushPromises();
    const segments = [
      ...document.body.querySelectorAll('[data-pc-name="pctogglebutton"]'),
    ];
    const shown = segments.map(
      (el) => el.querySelector('[aria-hidden="true"]')?.textContent,
    );
    const named = segments.map(
      (el) => el.querySelector(".sr-only")?.textContent,
    );
    expect(shown).toEqual(["Fit", "Actual", "Match"]);
    expect(named).toEqual(["Fit to panel", "Actual size", "Match panel size"]);
    const checked = document.body.querySelector(
      '[data-pc-name="pctogglebutton"][data-p-checked="true"]',
    );
    expect(checked?.className).toContain(
      "data-[p-checked=true]:bg-surface-100",
    );
    wrapper.unmount();
  });
});
