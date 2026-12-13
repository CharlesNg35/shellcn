import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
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
      },
    });
    const toolbar = wrapper.get('[aria-label="Remote desktop controls"]');
    expect(toolbar.element.closest(".dark")).not.toBeNull();
    wrapper.unmount();
  });
});
