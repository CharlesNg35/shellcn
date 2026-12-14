/* eslint-disable vue/one-component-per-file */
import { beforeEach, describe, expect, it } from "vitest";
import { defineComponent, h, nextTick, onMounted, onUnmounted } from "vue";
import { mount, type MountingOptions } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import DockPanel from "./DockPanel.vue";
import DockItemsHost from "./DockItemsHost.vue";
import type { Action } from "@/types/projection";
import { useDockStore } from "@/stores/dock";
import { BOTTOM_DOCK_ATTR } from "@/composables/useDockedBand";
import ConfirmationEventBus from "primevue/confirmationeventbus";
import type { ConfirmationOptions } from "primevue/confirmationoptions";
import { provideCloseScope, useCloseGuard } from "@/panels/core/closeGuard";

// The bottom dock as the workspace mounts it: the pane plus the host that
// teleports each item's panel into it.
function mountDock(options: {
  props: { connectionId: string; actions?: Action[] };
  global?: MountingOptions<unknown>["global"];
}) {
  const Harness = defineComponent({
    setup: () => () => [
      h(DockPanel, { connectionId: options.props.connectionId }),
      h(DockItemsHost, options.props),
    ],
  });
  return mount(Harness, { global: options.global, attachTo: document.body });
}

describe("DockPanel", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    document.body.innerHTML = "";
  });

  it("asks before closing a dock tab whose form has unsaved changes", async () => {
    const dirty: Record<string, boolean> = { form: true, clean: false };
    const Form = defineComponent({
      props: { title: { type: String, default: "" } },
      setup(props) {
        useCloseGuard(() => dirty[props.title] ?? false);
        return () => h("div", props.title);
      },
    });
    const PanelHostStub = defineComponent({
      props: {
        title: { type: String, default: "" },
        closeScope: { type: String, default: "" },
      },
      setup(props) {
        provideCloseScope(() => props.closeScope);
        return () => h(Form, { title: props.title });
      },
    });
    const dock = useDockStore();
    const item = (id: string) => ({
      id,
      title: id,
      panel: "form" as const,
      source: { routeId: `x.${id}`, method: "GET" as const },
    });
    dock.open("c1", item("clean"));
    const wrapper = mountDock({
      props: { connectionId: "c1" },
      global: { stubs: { AppIcon: true, PanelHost: PanelHostStub } },
    });
    dock.open("c1", item("form"));
    await nextTick();

    const asked: ConfirmationOptions[] = [];
    const onConfirm = (o: ConfirmationOptions) => void asked.push(o);
    ConfirmationEventBus.on("confirm", onConfirm);
    await wrapper.get('button[aria-label="Close form"]').trigger("click");
    await nextTick();
    expect(asked).toHaveLength(1);
    expect(asked[0].header).toBe("Close this tab?");
    asked[0].reject?.();
    await nextTick();
    expect(dock.state("c1").items.map((i) => i.id)).toContain("form");

    await wrapper.get('button[aria-label="Close form"]').trigger("click");
    await nextTick();
    asked[1].accept?.();
    await nextTick();
    expect(dock.state("c1").items.map((i) => i.id)).not.toContain("form");

    await wrapper.get('button[aria-label="Close clean"]').trigger("click");
    await nextTick();
    ConfirmationEventBus.off("confirm", onConfirm);
    expect(asked).toHaveLength(2);
    expect(dock.state("c1").items).toHaveLength(0);
  });

  it("hands the connection's actions to the docked panel so its toolbar can resolve them", async () => {
    const seen: unknown[] = [];
    const PanelHostStub = defineComponent({
      props: { actions: { type: Array, default: () => [] } },
      setup(props) {
        seen.push(props.actions);
        return () => h("div");
      },
    });
    const actions: Action[] = [
      {
        id: "res.prune",
        label: "Prune",
        routeId: "res.prune",
        risk: "destructive",
        requiresConfirm: true,
      },
    ];
    useDockStore().open("c1", {
      id: "preview",
      title: "Preview",
      panel: "table",
      source: { routeId: "res.prunable", method: "GET" },
    });
    mountDock({
      props: { connectionId: "c1", actions },
      global: { stubs: { AppIcon: true, PanelHost: PanelHostStub } },
    });
    await nextTick();
    expect(seen).toEqual([actions]);
  });

  it("marks itself bottom-docked so toasts clear its tab strip", () => {
    useDockStore().open("c1", {
      id: "logs",
      title: "logs",
      panel: "form",
      source: { routeId: "x.logs", method: "GET" },
    });
    const wrapper = mount(DockPanel, {
      props: { connectionId: "c1" },
      global: { stubs: { AppIcon: true, PanelHost: true } },
    });
    expect(wrapper.attributes()).toHaveProperty(BOTTOM_DOCK_ATTR);
  });

  it("bounds long dock tab labels with a full title", () => {
    const dock = useDockStore();
    const title = "Very long log stream title that should not expand the dock";
    dock.open("c1", {
      id: "logs",
      title,
      panel: "log_stream",
      source: { routeId: "x.logs", method: "WS" },
    });

    const wrapper = mountDock({
      props: { connectionId: "c1" },
      global: {
        stubs: {
          AppIcon: true,
          Button: {
            template: "<button><slot /></button>",
          },
          PanelHost: true,
        },
      },
    });

    const tab = wrapper.get(`button[title="${title}"]`);
    expect(tab.classes()).toContain("max-w-48");
    expect(tab.classes()).toContain("overflow-hidden");
    expect(tab.get("span").classes()).toEqual(
      expect.arrayContaining(["min-w-0", "flex-1", "truncate"]),
    );
  });

  it("destroys a closed dock tab and starts a reopened one fresh", async () => {
    const log: string[] = [];
    const PanelHostStub = defineComponent({
      props: { title: { type: String, default: "" } },
      setup(props) {
        onMounted(() => log.push(`mount:${props.title}`));
        onUnmounted(() => log.push(`unmount:${props.title}`));
        return () => h("div", props.title);
      },
    });
    const dock = useDockStore();
    const item = (id: string) => ({
      id,
      title: id,
      panel: "terminal" as const,
      source: { routeId: `x.${id}`, method: "WS" as const },
    });
    dock.open("c1", item("one"));
    mountDock({
      props: { connectionId: "c1" },
      global: { stubs: { AppIcon: true, PanelHost: PanelHostStub } },
    });
    await nextTick();
    dock.open("c1", item("two"));
    await nextTick();
    expect(log).toEqual(["mount:one", "mount:two"]);

    dock.close("c1", "one");
    await nextTick();
    await nextTick();
    expect(log).toContain("unmount:one");
    expect(log).not.toContain("unmount:two");

    dock.open("c1", item("one"));
    await nextTick();
    expect(log.filter((e) => e === "mount:one")).toHaveLength(2);
  });

  it("holds a restored confirm-gated item until the user reconnects it", async () => {
    const mounted: string[] = [];
    const PanelHostStub = defineComponent({
      props: { title: { type: String, default: "" } },
      setup(props) {
        onMounted(() => mounted.push(props.title));
        return () => h("div", props.title);
      },
    });
    const dock = useDockStore();
    dock.hydrate({
      c1: {
        items: [
          {
            id: "shell",
            title: "Docker Shell",
            panel: "terminal",
            source: { routeId: "docker.engine.shell", method: "WS" },
            requiresConfirm: true,
          },
        ],
        activeId: "shell",
        collapsed: false,
        height: 280,
      },
    });
    const w = mountDock({
      props: { connectionId: "c1" },
      global: { stubs: { AppIcon: true, PanelHost: PanelHostStub } },
    });
    expect(w.find('[data-test="dock-held"]').text()).toContain(
      "needs your confirmation",
    );
    expect(mounted).toEqual([]);

    await w
      .findAll("button")
      .find((b) => b.text() === "Reconnect Docker Shell")!
      .trigger("click");
    await nextTick();
    expect(mounted).toEqual(["Docker Shell"]);
    expect(w.find('[data-test="dock-held"]').exists()).toBe(false);
  });
});
