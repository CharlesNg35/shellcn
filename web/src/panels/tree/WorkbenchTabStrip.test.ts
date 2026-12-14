import { beforeEach, describe, expect, it } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import WorkbenchTabStrip from "./WorkbenchTabStrip.vue";
import { closeScope, useCloseGuardsStore } from "@/stores/closeGuards";
import { useEndedWatchesStore } from "@/stores/endedWatches";
import type { OpenView } from "@/stores/workspace";

const views: OpenView[] = [
  { id: "a", title: "Alpha", kind: "list" },
  { id: "b", title: "Beta", kind: "list", pinned: true },
  { id: "c", title: "Gamma", kind: "list" },
];

beforeEach(() => setActivePinia(createPinia()));

function mountStrip() {
  return mount(WorkbenchTabStrip, {
    props: {
      connectionId: "c1",
      views,
      activeId: "a",
      isLive: (v) => v.id === "c",
    },
    global: {
      stubs: {
        AppIcon: true,
        VueDraggable: { template: "<div><slot /></div>" },
      },
    },
    attachTo: document.body,
  });
}

describe("WorkbenchTabStrip", () => {
  it("closes a tab on middle click", async () => {
    const w = mountStrip();
    const tab = w.findAll('[data-test="view-tab"]')[2]!.element.parentElement!;
    tab.dispatchEvent(new MouseEvent("auxclick", { button: 1, bubbles: true }));
    expect(w.emitted("close")).toEqual([["c"]]);
    w.unmount();
  });

  it("offers close others / to the right, skipping pinned tabs", async () => {
    const w = mountStrip();
    const first = w.findAll('[data-test="view-tab"]')[0]!.element
      .parentElement!;
    first.dispatchEvent(
      new MouseEvent("contextmenu", { bubbles: true, cancelable: true }),
    );
    await flushPromises();
    const items = [...document.querySelectorAll('[role="menuitem"]')];
    const others = items.find((i) => i.textContent?.includes("Close others"));
    (others?.querySelector("a, div") as HTMLElement | null)?.click();
    await flushPromises();
    expect(w.emitted("close-many")?.[0]).toEqual([["c"]]);
    w.unmount();
  });

  it("marks guarded tabs dirty and live tabs live", async () => {
    useCloseGuardsStore().set(closeScope("view", "c1", "a"), "g", "unsaved");
    const w = mountStrip();
    expect(w.findAll('[data-test="tab-dirty"]')).toHaveLength(1);
    expect(w.findAll('[data-test="tab-live"]')).toHaveLength(1);
    expect(w.find('[aria-current="page"]').text()).toContain("Alpha");
    w.unmount();
  });
});

describe("WorkbenchTabStrip live dot", () => {
  it("greys a live tab whose watch ended, and turns green again once it runs", async () => {
    const ended = useEndedWatchesStore();
    ended.set(closeScope("view", "c1", "c"), "w", "Live updates stopped.");
    const w = mountStrip();
    expect(w.findAll('[data-test="tab-live"]')).toHaveLength(0);
    const stopped = w.findAll('[data-test="tab-live-stopped"]');
    expect(stopped).toHaveLength(1);
    expect(stopped[0]!.attributes("title")).toBe("Live updates stopped");
    expect(w.text()).toContain("(live updates stopped)");

    ended.set(closeScope("view", "c1", "c"), "w", null);
    await flushPromises();
    expect(w.findAll('[data-test="tab-live"]')).toHaveLength(1);
    expect(w.findAll('[data-test="tab-live-stopped"]')).toHaveLength(0);
    w.unmount();
  });
});
