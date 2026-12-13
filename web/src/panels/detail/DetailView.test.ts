import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import { useWorkspaceInvalidationStore } from "@/stores/workspaceInvalidation";
import type { Action } from "@/types/projection";
import { createPinia, setActivePinia } from "pinia";
import DetailView from "./DetailView.vue";

class FakeResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}

describe("DetailView", () => {
  let wrapper: VueWrapper | undefined;

  beforeEach(() => {
    // PrimeVue's TabList schedules an unguarded setTimeout(updateInkBar, 150) on
    // mount; fake timers keep it from firing after this file's jsdom is torn
    // down (which would throw "HTMLElement is not defined").
    vi.useFakeTimers();
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    setActivePinia(createPinia());
  });

  afterEach(() => {
    wrapper?.unmount();
    wrapper = undefined;
    vi.clearAllTimers();
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("opens the declared default tab first", () => {
    wrapper = mount(DetailView, {
      props: {
        connectionId: "c1",
        row: {
          name: "doc-1",
          ref: { kind: "document", name: "doc-1", uid: "doc-1" },
        },
        actions: [],
        detail: {
          header: { title: "${resource.name}" },
          defaultTab: "editor",
          tabs: [
            { key: "document", label: "Document", panel: "document" },
            { key: "editor", label: "Editor", panel: "code_editor" },
          ],
        },
      },
      global: {
        stubs: {
          PanelHost: {
            props: ["panel"],
            template: '<div data-test="panel">{{ panel }}</div>',
          },
          AppIcon: true,
        },
      },
    });

    expect(wrapper.get('[data-test="panel"]').text()).toBe("code_editor");
  });

  it("points every tab at the rendered tab panel", () => {
    wrapper = mount(DetailView, {
      props: {
        connectionId: "c1",
        row: { name: "doc-1" },
        actions: [],
        detail: {
          header: { title: "${resource.name}" },
          tabs: [
            { key: "document", label: "Document", panel: "document" },
            { key: "editor", label: "Editor", panel: "code_editor" },
          ],
        },
      },
      global: {
        stubs: {
          PanelHost: { template: '<div data-test="panel" />' },
          AppIcon: true,
        },
      },
    });

    const panel = wrapper.get('[role="tabpanel"]');
    const tabs = wrapper.findAll('[role="tab"]');
    expect(tabs).toHaveLength(2);
    for (const tab of tabs) {
      expect(tab.attributes("aria-controls")).toBe(panel.attributes("id"));
      expect(tab.classes()).toContain("cursor-pointer");
    }
    expect(panel.attributes("aria-label")).toBe("Document");
  });

  it("hides tabs whose visibleWhen fails against the active row", () => {
    wrapper = mount(DetailView, {
      props: {
        connectionId: "c1",
        row: {
          name: "ubuntu-template",
          template: true,
          ref: { kind: "qemu", name: "ubuntu-template", uid: "900" },
        },
        actions: [],
        detail: {
          header: { title: "${resource.name}" },
          defaultTab: "metrics",
          tabs: [
            { key: "summary", label: "Summary", panel: "object_detail" },
            { key: "backups", label: "Backups", panel: "table" },
            {
              key: "metrics",
              label: "Metrics",
              panel: "metrics",
              visibleWhen: {
                allOf: [{ field: "template", op: "neq", value: true }],
              },
            },
            {
              key: "console",
              label: "Console",
              panel: "terminal",
              visibleWhen: {
                allOf: [{ field: "template", op: "neq", value: true }],
              },
            },
          ],
        },
      },
      global: {
        stubs: {
          PanelHost: {
            props: ["panel"],
            template: '<div data-test="panel">{{ panel }}</div>',
          },
          AppIcon: true,
        },
      },
    });

    expect(wrapper.get('[data-test="panel"]').text()).toBe("object_detail");
    expect(wrapper.text()).toContain("Summary");
    expect(wrapper.text()).not.toContain("Metrics");
    expect(wrapper.text()).not.toContain("Console");
  });

  it("updates the header status without remounting the active panel", async () => {
    let mounts = 0;
    let unmounts = 0;
    wrapper = mount(DetailView, {
      props: {
        connectionId: "c1",
        row: {
          state: "running",
          ref: { kind: "container", name: "web", uid: "abc123" },
        },
        actions: [],
        detail: {
          header: { title: "${resource.name}", statusField: "state" },
          tabs: [{ key: "summary", label: "Summary", panel: "object_detail" }],
        },
      },
      global: {
        stubs: {
          PanelHost: {
            props: ["record", "panelInstanceKey"],
            mounted() {
              mounts += 1;
            },
            unmounted() {
              unmounts += 1;
            },
            template:
              '<div data-test="panel">{{ record.state }} {{ panelInstanceKey }}</div>',
          },
          AppIcon: true,
        },
      },
    });

    expect(wrapper.text()).toContain("running");
    expect(mounts).toBe(1);

    await wrapper.setProps({
      row: {
        state: "exited",
        ref: { kind: "container", name: "web", uid: "abc123" },
      },
    });

    expect(wrapper.text()).toContain("exited");
    expect(mounts).toBe(1);
    expect(unmounts).toBe(0);
  });

  it("keeps the active tab when row updates only change other visible tabs", async () => {
    wrapper = mount(DetailView, {
      props: {
        connectionId: "c1",
        row: {
          name: "vm-1",
          template: true,
          ref: { kind: "qemu", name: "vm-1", uid: "100" },
        },
        actions: [],
        detail: {
          header: { title: "${resource.name}" },
          tabs: [
            { key: "summary", label: "Summary", panel: "object_detail" },
            {
              key: "console",
              label: "Console",
              panel: "terminal",
              visibleWhen: {
                allOf: [{ field: "template", op: "neq", value: true }],
              },
            },
            { key: "backups", label: "Backups", panel: "table" },
          ],
        },
      },
      global: {
        stubs: {
          PanelHost: {
            props: ["panel"],
            template: '<div data-test="panel">{{ panel }}</div>',
          },
          AppIcon: true,
        },
      },
    });

    const backups = wrapper
      .findAll('[role="tab"]')
      .find((tab) => tab.text().includes("Backups"));
    expect(backups).toBeTruthy();
    await backups!.trigger("click");
    expect(wrapper.get('[data-test="panel"]').text()).toBe("table");

    await wrapper.setProps({
      row: {
        name: "vm-1",
        template: false,
        ref: { kind: "qemu", name: "vm-1", uid: "100" },
      },
    });

    expect(wrapper.text()).toContain("Console");
    expect(wrapper.get('[data-test="panel"]').text()).toBe("table");
  });

  it("leaves before invalidating when an action removes the resource", async () => {
    const order: string[] = [];
    const store = useWorkspaceInvalidationStore();
    vi.spyOn(store, "invalidate").mockImplementation(() => {
      order.push("invalidate");
    });
    const terminate = {
      id: "terminate",
      label: "Terminate",
      routeId: "x.terminate",
      risk: "privileged",
      onSuccess: { navigate: "list" },
    } as unknown as Action;
    const keep = { ...terminate, id: "cancel", onSuccess: undefined } as Action;
    wrapper = mount(DetailView, {
      props: {
        connectionId: "c1",
        row: { name: "s-1" },
        actions: [terminate, keep],
        detailActionIds: ["terminate", "cancel"],
        detail: {
          header: { title: "${resource.name}" },
          tabs: [{ key: "overview", label: "Overview", panel: "document" }],
        },
        onActionDone: () => order.push("leave"),
      },
      global: { stubs: { PanelHost: true, AppIcon: true } },
    });
    const bar = wrapper.findComponent({ name: "ActionBar" });
    bar.vm.$emit("done", terminate);
    await flushPromises();
    expect(order).toEqual(["leave", "invalidate"]);

    order.length = 0;
    bar.vm.$emit("done", keep);
    await flushPromises();
    expect(order).toEqual(["invalidate", "leave"]);
  });

  it("never leaves for an action run from a panel inside a tab", async () => {
    const order: string[] = [];
    const store = useWorkspaceInvalidationStore();
    vi.spyOn(store, "invalidate").mockImplementation(() => {
      order.push("invalidate");
    });
    const terminate = {
      id: "terminate",
      label: "Terminate",
      routeId: "x.terminate",
      risk: "privileged",
      onSuccess: { navigate: "list" },
    } as unknown as Action;
    const done: Action[] = [];
    wrapper = mount(DetailView, {
      props: {
        connectionId: "c1",
        row: { name: "server" },
        actions: [terminate],
        detail: {
          header: { title: "${resource.name}" },
          tabs: [{ key: "sessions", label: "Sessions", panel: "table" }],
        },
        onActionDone: (a: Action) => {
          done.push(a);
          order.push("done");
        },
      },
      global: {
        stubs: {
          PanelHost: {
            name: "PanelHost",
            props: ["panel"],
            emits: ["action-done"],
            template: "<div />",
          },
          AppIcon: true,
        },
      },
    });
    wrapper
      .findComponent({ name: "PanelHost" })
      .vm.$emit("action-done", terminate);
    await flushPromises();
    expect(order).toEqual(["invalidate", "done"]);
    expect(done[0]?.onSuccess?.navigate).toBeUndefined();
  });
});
