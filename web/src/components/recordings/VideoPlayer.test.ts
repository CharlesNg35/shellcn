import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import PrimeVue from "primevue/config";
import VideoPlayer from "./VideoPlayer.vue";

describe("VideoPlayer", () => {
  it("names the video for screen readers and keeps it within the window", () => {
    const wrapper = mount(VideoPlayer, {
      props: {
        src: "/api/recordings/r1/content",
        downloadSrc: "/api/recordings/r1/content?download=1",
        downloadName: "desk-r1.webm",
        label: "Desktop recording of desk",
      },
      global: { plugins: [PrimeVue] },
    });
    const video = wrapper.get("video");
    expect(video.attributes("aria-label")).toBe("Desktop recording of desk");
    expect(video.classes()).toContain("max-h-[calc(100dvh-15rem)]");
    wrapper.unmount();
  });
});
