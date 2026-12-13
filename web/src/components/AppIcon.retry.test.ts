import { describe, it, expect, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { h, type Component } from "vue";

const rocket: Component = { render: () => h("svg", { "data-icon": "rocket" }) };
let online = false;

vi.mock("./lucideIconRegistry", async (importActual) => {
  const actual = await importActual<typeof import("./lucideIconRegistry")>();
  const fetched = new Map<string, Component>();
  return {
    ...actual,
    cachedLucideIcon: (name?: string | null) =>
      name === "rocket" ? fetched.get("rocket") : actual.cachedLucideIcon(name),
    loadLucideIcon: async (name?: string | null) => {
      if (name !== "rocket") return actual.loadLucideIcon(name);
      if (!online) return undefined;
      fetched.set("rocket", rocket);
      return rocket;
    },
  };
});

const { default: AppIcon } = await import("./AppIcon.vue");

describe("AppIcon offline recovery", () => {
  it("fetches an icon again when the browser comes back online", async () => {
    const w = mount(AppIcon, {
      props: { icon: { type: "lucide", value: "rocket" } },
      attachTo: document.body,
    });
    await flushPromises();
    expect(w.find("[data-icon=rocket]").exists()).toBe(false);

    online = true;
    window.dispatchEvent(new Event("online"));
    await flushPromises();
    expect(w.find("[data-icon=rocket]").exists()).toBe(true);
    w.unmount();
  });

  it("listens for the browser coming online once, not once per icon", () => {
    const add = vi.spyOn(window, "addEventListener");
    const icons = Array.from({ length: 5 }, () =>
      mount(AppIcon, { props: { icon: { type: "lucide", value: "anchor" } } }),
    );
    expect(
      add.mock.calls.filter(([type]) => type === "online").length,
    ).toBeLessThanOrEqual(1);
    for (const icon of icons) icon.unmount();
    add.mockRestore();
  });
});
