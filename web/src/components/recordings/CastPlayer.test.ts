import { describe, it, expect, vi, beforeEach } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import PrimeVue from "primevue/config";

type Handler = () => void;
interface FakePlayer {
  dispose: () => void;
  getCurrentTime: () => number;
  seek: (location: number | string) => Promise<void>;
  addEventListener: (name: string, handler: Handler) => void;
  emit: (name: string) => void;
}

function fakePlayer(at = 0): FakePlayer {
  const handlers: Record<string, Handler[]> = {};
  return {
    dispose: vi.fn(),
    getCurrentTime: () => at,
    seek: vi.fn(async () => {}),
    addEventListener: (name, handler) => {
      (handlers[name] ??= []).push(handler);
    },
    emit: (name) => handlers[name]?.forEach((h) => h()),
  };
}

const create = vi.fn<(src: unknown, el: unknown, opts?: unknown) => FakePlayer>(
  () => fakePlayer(),
);
vi.mock("asciinema-player", () => ({ create }));
vi.mock("asciinema-player/dist/bundle/asciinema-player.css", () => ({}));

import CastPlayer from "./CastPlayer.vue";

const props = {
  src: "/api/recordings/r1/content",
  downloadSrc: "/api/recordings/r1/content?download=1",
  downloadName: "web-r1.cast",
  label: "Terminal recording of web",
};

function mountPlayer() {
  return mount(CastPlayer, { props, global: { plugins: [PrimeVue] } });
}

beforeEach(() => {
  create.mockReset();
  create.mockImplementation(() => fakePlayer());
});

describe("CastPlayer", () => {
  it("shows a skeleton while the player bundle is loading", async () => {
    const wrapper = mountPlayer();
    expect(wrapper.find('[data-test="skeleton-list"]').exists()).toBe(true);
    await flushPromises();
    expect(wrapper.find('[data-test="skeleton-list"]').exists()).toBe(false);
  });

  it("preloads the recording so a load failure shows before Play", async () => {
    mountPlayer();
    await flushPromises();
    expect(create).toHaveBeenCalledTimes(1);
    const [src, el, opts] = create.mock.calls[0];
    expect(src).toBe(props.src);
    expect(el).toBeInstanceOf(HTMLElement);
    expect(opts).toMatchObject({ fit: "both", preload: true, speed: 1 });
  });

  it("says a recording could not be loaded and retries it", async () => {
    const broken = fakePlayer();
    create.mockReturnValueOnce(broken);
    const wrapper = mountPlayer();
    await flushPromises();
    broken.emit("error");
    await flushPromises();
    const alert = wrapper.find('[role="alert"]');
    expect(alert.text()).toContain("could not be loaded");
    await alert.find("button").trigger("click");
    await flushPromises();
    expect(create).toHaveBeenCalledTimes(2);
    expect(wrapper.find('[role="alert"]').exists()).toBe(false);
  });

  it("changes speed at the same position and keeps playing", async () => {
    const first = fakePlayer(12.5);
    create.mockReturnValueOnce(first);
    const wrapper = mountPlayer();
    await flushPromises();
    first.emit("playing");
    const twice = wrapper.findAll("button").find((b) => b.text() === "2x");
    await twice!.trigger("click");
    await flushPromises();
    expect(first.dispose).toHaveBeenCalled();
    expect(create.mock.calls[1][2]).toMatchObject({
      speed: 2,
      startAt: 12.5,
      autoPlay: true,
    });
  });

  it("moves focus to Retry on failure and disables speed and download", async () => {
    const broken = fakePlayer();
    create.mockReturnValueOnce(broken);
    const wrapper = mount(CastPlayer, {
      props,
      attachTo: document.body,
      global: { plugins: [PrimeVue] },
    });
    await flushPromises();
    broken.emit("error");
    await flushPromises();
    const retry = wrapper.find('[role="alert"] button');
    expect(document.activeElement).toBe(retry.element);
    const twice = wrapper.findAll("button").find((b) => b.text() === "2x");
    expect(twice!.attributes("disabled")).toBeDefined();
    expect(wrapper.find("a[download]").exists()).toBe(false);
    wrapper.unmount();
  });

  it("focuses the player when it opens but not when the speed changes", async () => {
    create.mockImplementation((_src, el) => {
      const target = document.createElement("div");
      target.tabIndex = -1;
      (el as HTMLElement).appendChild(target);
      return fakePlayer();
    });
    const wrapper = mount(CastPlayer, {
      props,
      attachTo: document.body,
      global: { plugins: [PrimeVue] },
    });
    await flushPromises();
    const target = wrapper.find("[autofocus]");
    expect(document.activeElement).toBe(target.element);
    const twice = wrapper.findAll("button").find((b) => b.text() === "2x");
    (twice!.element as HTMLElement).focus();
    await twice!.trigger("click");
    await flushPromises();
    expect(document.activeElement).toBe(twice!.element);
    wrapper.unmount();
  });

  it("jumps to the start and the end with Home and End", async () => {
    const p = fakePlayer(4);
    create.mockReturnValueOnce(p);
    const wrapper = mountPlayer();
    await flushPromises();
    const region = wrapper.get('[role="region"]');
    expect(region.attributes("aria-label")).toBe("Terminal recording of web");
    const hint = wrapper.get(`#${region.attributes("aria-describedby")}`);
    expect(hint.text()).toContain("Home and End");
    await region.trigger("keydown", { key: "End" });
    await region.trigger("keydown", { key: "Home" });
    await region.trigger("keydown", { key: "End", ctrlKey: true });
    expect(p.seek).toHaveBeenNthCalledWith(1, "100%");
    expect(p.seek).toHaveBeenNthCalledWith(2, 0);
    expect(p.seek).toHaveBeenCalledTimes(2);
  });

  it("announces playing, pausing with the position, and the end", async () => {
    const p = fakePlayer(75);
    create.mockReturnValueOnce(p);
    const wrapper = mountPlayer();
    await flushPromises();
    const status = () => wrapper.get('[role="status"]').text();
    expect(status()).toBe("");
    p.emit("playing");
    await flushPromises();
    expect(status()).toBe("Playing");
    p.emit("pause");
    await flushPromises();
    expect(status()).toBe("Paused at 1m 15s");
    p.emit("ended");
    await flushPromises();
    expect(status()).toBe("Ended");
  });

  it("offers the recording for download", async () => {
    const wrapper = mountPlayer();
    await flushPromises();
    const link = wrapper.find("a[download]");
    expect(link.attributes("href")).toBe(props.downloadSrc);
    expect(link.attributes("download")).toBe(props.downloadName);
  });

  it("disposes the player on unmount", async () => {
    const player = fakePlayer();
    create.mockReturnValueOnce(player);
    const wrapper = mountPlayer();
    await flushPromises();
    wrapper.unmount();
    expect(player.dispose).toHaveBeenCalled();
  });
});
