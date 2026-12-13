/* eslint-disable vue/one-component-per-file */
import { beforeEach, describe, expect, it } from "vitest";
import {
  defineComponent,
  h,
  nextTick,
  onActivated,
  onDeactivated,
  onMounted,
  onUnmounted,
} from "vue";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { useDockStore } from "@/stores/dock";
import DockPanel from "./DockPanel.vue";
import DockItemsHost from "./DockItemsHost.vue";
import WorkspaceSplit from "./WorkspaceSplit.vue";
import { endPaneDrag, paneDrag, startPaneDrag } from "./paneDrag";

const log: string[] = [];
const PanelHostStub = defineComponent({
  props: { title: { type: String, default: "" } },
  setup(props) {
    onMounted(() => log.push(`mount:${props.title}`));
    onUnmounted(() => log.push(`unmount:${props.title}`));
    onActivated(() => log.push(`show:${props.title}`));
    onDeactivated(() => log.push(`hide:${props.title}`));
    return () => h("div", { "data-panel": props.title }, props.title);
  },
});

const terminal = (id: string) => ({
  id,
  title: id,
  panel: "terminal" as const,
  source: { routeId: `x.${id}`, method: "WS" as const },
});

// The workspace as ConnectionWorkspace lays it out: the split around the main
// content, the bottom dock while it has items, and the item host last.
function mountWorkspace(onDropTab?: (key: string) => void) {
  const dock = useDockStore();
  const Harness = defineComponent({
    setup: () => () => [
      h(
        WorkspaceSplit,
        { connectionId: "c1", onDropTab },
        { default: () => h("main", "content") },
      ),
      dock.items("c1", "bottom").length
        ? h(DockPanel, { connectionId: "c1" })
        : null,
      h(DockItemsHost, { connectionId: "c1" }),
    ],
  });
  return mount(Harness, {
    attachTo: document.body,
    global: { stubs: { AppIcon: true, PanelHost: PanelHostStub } },
  });
}

function paneOf(title: string): string | null | undefined {
  return document
    .querySelector(`[data-panel="${title}"]`)
    ?.closest("[data-dock-pane]")
    ?.getAttribute("data-dock-pane");
}

describe("WorkspaceSplit", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    document.body.innerHTML = "";
    log.length = 0;
    endPaneDrag();
  });

  it("moves a live panel between the dock and the side pane without remounting it", async () => {
    const dock = useDockStore();
    dock.open("c1", terminal("shell"));
    const w = mountWorkspace();
    await nextTick();
    expect(paneOf("shell")).toBe("bottom");
    expect(w.find('[data-test="dock-side"]').exists()).toBe(false);

    await w.get('[data-test="dock-to-side"]').trigger("click");
    await nextTick();
    await nextTick();
    expect(paneOf("shell")).toBe("side");
    expect(w.find('[data-test="dock-bottom"]').exists()).toBe(false);

    await w.get('[data-test="dock-to-bottom"]').trigger("click");
    await nextTick();
    await nextTick();
    expect(paneOf("shell")).toBe("bottom");
    expect(log.filter((e) => e.startsWith("mount"))).toEqual(["mount:shell"]);
    expect(log).not.toContain("unmount:shell");
    w.unmount();
  });

  it("shows one panel in each pane side by side", async () => {
    const dock = useDockStore();
    dock.open("c1", terminal("shell"));
    dock.open("c1", terminal("files"));
    dock.move("c1", "files", "side");
    mountWorkspace();
    await nextTick();
    await nextTick();
    expect(paneOf("shell")).toBe("bottom");
    expect(paneOf("files")).toBe("side");
  });

  it("opens a dragged workspace tab to the side on drop", async () => {
    const dropped: string[] = [];
    const w = mountWorkspace((key) => dropped.push(key));
    expect(w.find('[data-test="split-drop-zone"]').exists()).toBe(false);
    startPaneDrag(new Event("dragstart") as DragEvent, {
      connectionId: "c1",
      tabKey: "files",
    });
    await nextTick();
    const zone = w.get('[data-test="split-drop-zone"]');
    await zone.trigger("dragover");
    await zone.trigger("drop");
    expect(dropped).toEqual(["files"]);
    expect(paneDrag.value).toBeNull();
    await nextTick();
    expect(w.find('[data-test="split-drop-zone"]').exists()).toBe(false);
  });

  it("ignores a drag from another connection", async () => {
    const w = mountWorkspace();
    startPaneDrag(new Event("dragstart") as DragEvent, {
      connectionId: "c2",
      tabKey: "files",
    });
    await nextTick();
    expect(w.find('[data-test="split-drop-zone"]').exists()).toBe(false);
  });
});
