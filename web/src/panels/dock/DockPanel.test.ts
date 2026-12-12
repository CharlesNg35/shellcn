import { beforeEach, describe, expect, it } from "vitest";
import { defineComponent, h, nextTick, onMounted, onUnmounted } from "vue";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import DockPanel from "./DockPanel.vue";
import { useDockStore } from "@/stores/dock";

describe("DockPanel", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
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

    const wrapper = mount(DockPanel, {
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
    mount(DockPanel, {
      props: { connectionId: "c1" },
      global: { stubs: { AppIcon: true, PanelHost: PanelHostStub } },
    });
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
});
