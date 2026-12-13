import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import { installFetch } from "@/test/fetchMock";
import { useConnectionsStore } from "@/stores/connections";
import { useConnectionDialogsStore } from "@/stores/connectionDialogs";
import CommandPalette from "./CommandPalette.vue";

const icon = { type: "lucide" as const, value: "server" };

function router() {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: "/", name: "home", component: { template: "<div />" } },
      {
        path: "/connections/:id",
        name: "connection",
        component: { template: "<div />" },
      },
      {
        path: "/settings",
        name: "settings",
        component: { template: "<div />" },
      },
    ],
  });
}

const hooks = {
  showShortcuts: vi.fn(),
  toggleSidebar: vi.fn(),
  toggleTheme: vi.fn(),
};

beforeEach(() => {
  setActivePinia(createPinia());
  localStorage.clear();
  installFetch(() => ({ body: { ok: true } }));
});
afterEach(() => {
  document.body.innerHTML = "";
});

async function openPalette() {
  const r = router();
  await r.push("/");
  const wrapper = mount(CommandPalette, {
    props: { visible: false, hooks },
    global: { plugins: [r] },
    attachTo: document.body,
  });
  await wrapper.setProps({ visible: true });
  await flushPromises();
  return { wrapper, router: r };
}

function input(): HTMLInputElement {
  return document.querySelector<HTMLInputElement>('[role="combobox"]')!;
}

async function type(value: string): Promise<void> {
  const el = input();
  el.value = value;
  el.dispatchEvent(new Event("input"));
  await flushPromises();
}

function key(k: string): void {
  input().dispatchEvent(
    new KeyboardEvent("keydown", { key: k, bubbles: true }),
  );
}

describe("CommandPalette", () => {
  it("finds a connection among many and opens it with Enter", async () => {
    const conns = useConnectionsStore();
    conns.loaded = true;
    conns.connections = Array.from({ length: 300 }, (_, i) => ({
      id: `c${i}`,
      name: `node-${i}`,
      protocol: "ssh",
      icon,
      transport: "direct" as const,
    }));
    const { wrapper, router: r } = await openPalette();

    await type("node-299");
    const options = [
      ...document.querySelectorAll(
        '[data-palette-list] [role="option"][aria-selected]',
      ),
    ].map((o) => o.textContent ?? "");
    expect(options.some((o) => o.includes("node-299"))).toBe(true);
    expect(input().getAttribute("aria-activedescendant")).toBeTruthy();

    key("Enter");
    await flushPromises();
    expect(r.currentRoute.value.params.id).toBe("c299");
    expect(wrapper.emitted("update:visible")?.at(-1)).toEqual([false]);
  });

  it("runs commands and moves the highlight with the arrow keys", async () => {
    const conns = useConnectionsStore();
    conns.loaded = true;
    const { router: r } = await openPalette();

    await type("go to");
    const labels = [
      ...document.querySelectorAll(
        '[data-palette-list] [role="option"][aria-selected]',
      ),
    ].map((o) => o.textContent ?? "");
    expect(labels.length).toBeGreaterThan(1);
    key("ArrowDown");
    await flushPromises();
    expect(
      document.querySelector('[data-palette-list] [aria-selected="true"]')
        ?.textContent,
    ).toContain(labels[1]!.trim().slice(0, 8));

    await type("open settings");
    key("Enter");
    await flushPromises();
    expect(r.currentRoute.value.name).toBe("settings");
    expect(useConnectionDialogsStore().visible).toBe(false);
  });

  it("runs the top hit of a fresh query even right after reopening", async () => {
    const conns = useConnectionsStore();
    conns.loaded = true;
    conns.connections = [
      { id: "c1", name: "web", protocol: "ssh", icon, transport: "direct" },
    ];
    const { wrapper, router: r } = await openPalette();
    await type("web");
    await wrapper.setProps({ visible: false });
    await wrapper.setProps({ visible: true });
    await flushPromises();
    const el = input();
    el.value = "open settings";
    el.dispatchEvent(new Event("input"));
    key("Enter");
    await flushPromises();
    expect(r.currentRoute.value.name).toBe("settings");
  });

  it("says so when nothing matches", async () => {
    useConnectionsStore().loaded = true;
    await openPalette();
    await type("zzzz-nothing");
    expect(document.body.textContent).toContain("Nothing matches");
  });

  it("returns focus to what opened it when dismissed", async () => {
    const opener = document.createElement("button");
    document.body.appendChild(opener);
    opener.focus();
    const r = router();
    await r.push("/");
    const wrapper = mount(CommandPalette, {
      props: { visible: false, hooks },
      global: { plugins: [r] },
      attachTo: document.body,
    });
    await wrapper.setProps({ visible: true });
    await flushPromises();
    expect(document.activeElement).not.toBe(opener);
    await wrapper.setProps({ visible: false });
    wrapper.findComponent({ name: "Dialog" }).vm.$emit("after-hide");
    await flushPromises();
    expect(document.activeElement).toBe(opener);
  });
});
