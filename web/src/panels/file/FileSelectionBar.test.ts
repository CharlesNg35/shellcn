import { afterEach, describe, expect, it, vi } from "vitest";
import { ref } from "vue";
import { flushPromises, mount } from "@vue/test-utils";
import FileSelectionBar from "./FileSelectionBar.vue";

const barWidth = ref(0);
// jsdom has no layout: the bar takes this width and every control its
// estimate.
vi.mock("@vueuse/core", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@vueuse/core")>()),
  useElementSize: () => ({ width: barWidth, height: ref(40) }),
}));

const props = {
  count: 2,
  allSelected: false,
  someSelected: true,
  canMove: true,
  canCopy: true,
  canChmod: true,
  canArchive: true,
  canDelete: true,
  busy: false,
  peerPath: "/srv/beta",
};

function buttons(w: ReturnType<typeof mount>): string[] {
  return w.findAll("button").map((b) => b.text().trim());
}

function menuItem(label: string): HTMLElement | undefined {
  return [
    ...document.body.querySelectorAll<HTMLElement>('[role="menuitem"]'),
  ].find((el) => el.textContent?.includes(label));
}

afterEach(() => {
  document.body.innerHTML = "";
});

describe("FileSelectionBar", () => {
  it("shows every action in a wide bar", () => {
    barWidth.value = 1400;
    const w = mount(FileSelectionBar, { props });
    expect(buttons(w)).toEqual([
      "Move",
      "Copy",
      "Download zip",
      "Copy to other pane",
      "Move to other pane",
      "Permissions",
      "Delete",
      "Clear",
    ]);
  });

  it("keeps the leading actions inline while they fit and folds the rest", async () => {
    barWidth.value = 800;
    const w = mount(FileSelectionBar, { attachTo: document.body, props });
    expect(buttons(w)).toEqual([
      "Move",
      "Copy",
      "Download zip",
      "More",
      "Delete",
      "Clear",
    ]);
    await w.get('[aria-label="More selection actions"]').trigger("click");
    await flushPromises();
    expect(menuItem("Copy to other pane")).toBeTruthy();
    expect(menuItem("Permissions")).toBeTruthy();
    expect(menuItem("Download zip")).toBeUndefined();
    w.unmount();
  });

  it("keeps Move in a half pane and folds the rest into More, with Delete and Clear", async () => {
    barWidth.value = 560;
    const w = mount(FileSelectionBar, { attachTo: document.body, props });
    expect(buttons(w)).toEqual(["Move", "More", "Delete", "Clear"]);
    expect(w.text()).toContain("2 selected");

    await w.get('[aria-label="More selection actions"]').trigger("click");
    await flushPromises();
    menuItem("Copy to other pane")!
      .querySelector<HTMLElement>("a,div")!
      .click();
    expect(w.emitted("copy-to-peer")).toHaveLength(1);
    w.unmount();
  });
});
