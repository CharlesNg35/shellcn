import { afterEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { Anchor, Rocket, Ship } from "@lucide/vue";
import type { Component } from "vue";

type Load = () => Promise<Component>;

const map = vi.hoisted(() => ({
  failNext: 0,
  icons: {} as Record<string, () => Promise<unknown>>,
}));

// Reading the map fails like a dynamic import that could not be fetched: the
// registry's loader-map promise rejects either way.
vi.mock("./lucideIconLoaders", () => ({
  get iconModules() {
    if (map.failNext > 0) {
      map.failNext--;
      throw new Error("Failed to fetch dynamically imported module");
    }
    return map.icons;
  },
}));

function deferred(component: Component) {
  let release!: () => void;
  const ready = new Promise<void>((resolve) => (release = resolve));
  const load: Load = () => ready.then(() => component);
  return { load, release };
}

async function freshRegistry() {
  vi.resetModules();
  const registry = await import("./lucideIconRegistry");
  const { default: AppIcon } = await import("./AppIcon.vue");
  return { ...registry, AppIcon };
}

afterEach(() => {
  map.failNext = 0;
  map.icons = {};
});

describe("lucideIconRegistry loading", () => {
  it("retries the loader map after a failed fetch instead of caching the failure", async () => {
    map.failNext = 1;
    map.icons = { "./rocket.mjs": () => Promise.resolve(Rocket) };
    const { loadLucideIcon } = await freshRegistry();

    expect(await loadLucideIcon("rocket")).toBeUndefined();
    expect(await loadLucideIcon("rocket")).toBe(Rocket);
  });

  it("retries an icon whose chunk failed to load", async () => {
    let attempts = 0;
    map.icons = {
      "./rocket.mjs": () =>
        ++attempts === 1
          ? Promise.reject(new Error("chunk failed"))
          : Promise.resolve(Rocket),
    };
    const { loadLucideIcon, cachedLucideIcon } = await freshRegistry();

    expect(await loadLucideIcon("rocket")).toBeUndefined();
    expect(cachedLucideIcon("rocket")).toBeUndefined();
    expect(await loadLucideIcon("rocket")).toBe(Rocket);
    expect(attempts).toBe(2);
  });

  it("replaces the placeholder once a slow icon arrives", async () => {
    const anchor = deferred(Anchor);
    map.icons = { "./anchor.mjs": anchor.load };
    const { AppIcon } = await freshRegistry();

    const w = mount(AppIcon, {
      props: { icon: { type: "lucide", value: "anchor" } },
    });
    await flushPromises();
    expect(w.find("svg").classes()).toContain("opacity-30");

    anchor.release();
    await flushPromises();
    expect(w.find("svg").classes()).toContain("lucide-anchor");
    expect(w.find("svg").classes()).not.toContain("opacity-30");
  });

  it("keeps the newest icon when a slower, older request lands last", async () => {
    const anchor = deferred(Anchor);
    map.icons = {
      "./anchor.mjs": anchor.load,
      "./ship.mjs": () => Promise.resolve(Ship),
    };
    const { AppIcon } = await freshRegistry();

    const w = mount(AppIcon, {
      props: { icon: { type: "lucide", value: "anchor" } },
    });
    await w.setProps({ icon: { type: "lucide", value: "ship" } });
    await flushPromises();
    anchor.release();
    await flushPromises();
    expect(w.find("svg").classes()).toContain("lucide-ship");
  });

  it("settles on the fallback glyph when the loader map cannot load", async () => {
    map.failNext = 2;
    const { AppIcon } = await freshRegistry();

    const w = mount(AppIcon, {
      props: { icon: { type: "lucide", value: "anchor" } },
    });
    await flushPromises();
    expect(w.find("svg").classes()).toContain("lucide-circle");
    expect(w.find("svg").classes()).not.toContain("opacity-30");
  });
});
