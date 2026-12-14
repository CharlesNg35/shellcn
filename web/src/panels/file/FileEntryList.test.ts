import { describe, expect, it, vi } from "vitest";
import { mount } from "@vue/test-utils";
import { defineComponent, h, nextTick } from "vue";
import type { FileEntry } from "@/types/projection";
import FileEntryList from "./FileEntryList.vue";

const entries: FileEntry[] = [
  { name: "docs", path: "/docs", isDir: true },
  { name: "a.txt", path: "/a.txt", isDir: false, size: 1 },
  { name: "b.txt", path: "/b.txt", isDir: false, size: 2 },
];

function render(props: Record<string, unknown> = {}) {
  return mount(FileEntryList, {
    attachTo: document.body,
    props: { entries, loading: false, selectable: true, ...props },
  });
}

describe("FileEntryList keyboard", () => {
  it("moves focus with arrows and opens with Enter", async () => {
    const w = render();
    const rows = w.findAll('[role="row"][data-row]');
    (rows[0].element as HTMLElement).focus();
    await rows[0].trigger("keydown", { key: "ArrowDown" });
    await nextTick();
    expect(document.activeElement).toBe(rows[1].element);
    await rows[1].trigger("keydown", { key: "Enter" });
    expect(w.emitted("open")?.[0]).toEqual([entries[1]]);
    w.unmount();
  });

  it("goes up with Backspace, toggles with Space and selects ranges", async () => {
    const w = render();
    const rows = w.findAll('[role="row"][data-row]');
    await rows[0].trigger("keydown", { key: "Backspace" });
    expect(w.emitted("up")).toHaveLength(1);
    await rows[0].trigger("keydown", { key: " " });
    expect(w.emitted("toggle")?.[0]).toEqual([entries[0]]);
    await rows[0].trigger("keydown", { key: "ArrowDown", shiftKey: true });
    expect(w.emitted("select-range")?.[0]).toEqual([["/docs", "/a.txt"]]);
    await rows[0].trigger("keydown", { key: "a", ctrlKey: true });
    expect(w.emitted("select-all")).toHaveLength(1);
    w.unmount();
  });

  it("names each row by its file and acts on the row from any cell", async () => {
    const w = render();
    const row = w.findAll('[role="row"][data-row]')[1]!;
    expect(row.attributes("aria-label")).toBe("a.txt");
    const cells = row.findAll('[role="gridcell"]');
    expect(cells.length).toBeGreaterThan(1);
    await cells.at(-1)!.trigger("click");
    expect(w.emitted("select")?.[0]).toEqual([entries[1]]);
    w.unmount();
  });

  it("a click on the size cell focuses its row, so ArrowDown moves on from it", async () => {
    const w = render();
    const rows = w.findAll('[role="row"][data-row]');
    const size = rows[1]!.findAll('[role="gridcell"]').at(-1)!;
    // A real click focuses the nearest focusable ancestor: the row.
    (rows[1]!.element as HTMLElement).focus();
    await size.trigger("click");
    expect(document.activeElement).toBe(rows[1]!.element);
    expect(w.emitted("select")?.at(-1)).toEqual([entries[1]]);
    await rows[1]!.trigger("keydown", { key: "ArrowDown" });
    await nextTick();
    expect(document.activeElement).toBe(rows[2]!.element);
    expect(w.emitted("select")?.at(-1)).toEqual([entries[2]]);
    w.unmount();
  });

  it("never makes the scroller a tab stop of its own", () => {
    const many = Array.from({ length: 150 }, (_, i) => ({
      name: `f${i}.txt`,
      path: `/f${i}.txt`,
      isDir: false,
    }));
    const w = render({ entries: many });
    const scroller = w.find('[data-pc-name="virtualscroller"]');
    expect(scroller.exists()).toBe(true);
    expect(scroller.attributes("tabindex")).toBe("-1");
    w.unmount();
  });

  it("holds focus on the list when a folder is empty, for the pane's keys", () => {
    const w = render({ entries: [] });
    (w.vm as unknown as { focusActive: () => void }).focusActive();
    expect(document.activeElement).toBe(w.element);
    w.unmount();
  });

  it("extends a checkbox selection with Shift-click", async () => {
    const w = render();
    const boxes = w.findAll("[data-check]");
    await boxes[0].trigger("click");
    await boxes[2].trigger("click", { shiftKey: true });
    expect(w.emitted("select-range")?.[0]).toEqual([
      ["/docs", "/a.txt", "/b.txt"],
    ]);
    w.unmount();
  });

  it("shows an empty folder as a drop target when uploads are allowed", () => {
    const w = render({ entries: [], canUpload: true });
    expect(w.text()).toContain("This folder is empty.");
    expect(w.text()).toContain("Drop files here");
    w.unmount();
  });

  it("is one tab stop with no buttons nested in options", async () => {
    const w = render();
    expect(w.find('[role="option"]').exists()).toBe(false);
    const stops = () =>
      w
        .findAll('[role="row"][data-row]')
        .filter((b) => b.attributes("tabindex") === "0");
    expect(stops()).toHaveLength(1);
    expect(
      w
        .findAll("[data-check] input")
        .every((c) => c.attributes("tabindex") === "-1"),
    ).toBe(true);
    const rows = w.findAll('[role="row"][data-row]');
    (rows[0].element as HTMLElement).focus();
    await rows[0].trigger("keydown", { key: "ArrowDown" });
    await nextTick();
    expect(stops()).toHaveLength(1);
    expect(stops()[0].attributes("data-row")).toBe("1");
    w.unmount();
  });

  it("renames with F2 and deletes with Delete", async () => {
    const w = render();
    const rows = w.findAll('[role="row"][data-row]');
    await rows[1].trigger("keydown", { key: "F2" });
    expect(w.emitted("rename")?.[0]).toEqual([entries[1]]);
    await rows[1].trigger("keydown", { key: "Delete" });
    expect(w.emitted("delete")?.[0]).toEqual([entries[1]]);
    w.unmount();
  });

  it("keeps the tab stop on the same entry across refreshes and focuses the next row after a delete", async () => {
    const w = render();
    const stop = () =>
      w
        .findAll('[role="row"][data-row]')
        .filter((b) => b.attributes("tabindex") === "0");
    const rows = w.findAll('[role="row"][data-row]');
    (rows[0].element as HTMLElement).focus();
    await rows[0].trigger("keydown", { key: "ArrowDown" });
    await rows[1].trigger("keydown", { key: "ArrowDown" });
    await nextTick();
    await w.setProps({
      entries: [{ name: "aaa", path: "/aaa", isDir: true }, ...entries],
    });
    expect(stop().map((b) => b.attributes("aria-label"))).toEqual(["b.txt"]);
    await w.setProps({ entries: entries.slice(0, 2) });
    (document.activeElement as HTMLElement | null)?.blur();
    (w.vm as unknown as { focusActive: () => void }).focusActive();
    await nextTick();
    expect(document.activeElement?.getAttribute("aria-label")).toBe("a.txt");
    expect(stop()).toHaveLength(1);
    w.unmount();
  });

  it("keeps a tab stop when the active row is outside the rendered window", async () => {
    const many: FileEntry[] = Array.from({ length: 300 }, (_, i) => ({
      name: `f${String(i).padStart(3, "0")}`,
      path: `/f${i}`,
      isDir: false,
    }));
    // jsdom has no layout, so a stub renders a fixed window like the scroller.
    const WindowedScroller = defineComponent({
      props: { items: { type: Array, default: () => [] } },
      setup(props, { slots, expose }) {
        expose({ scrollToIndex: () => {} });
        return () =>
          h("div", [
            slots.content?.({
              items: props.items.slice(0, 20),
              styleClass: "",
              contentRef: () => {},
              contentStyle: {},
            }),
          ]);
      },
    });
    const w = mount(FileEntryList, {
      attachTo: document.body,
      props: { entries: many, loading: false, selectedPath: "/f250" },
      global: { stubs: { VirtualScroller: WindowedScroller } },
    });
    await nextTick();
    const rendered = w.findAll('[role="row"][data-row]');
    expect(rendered.length).toBeLessThan(300);
    expect(
      rendered.filter((b) => b.attributes("tabindex") === "0"),
    ).toHaveLength(1);
    w.unmount();
  });
});

describe("FileEntryList loading", () => {
  it("says it is still waiting once a listing takes a while", async () => {
    vi.useFakeTimers();
    try {
      const w = render({ loading: true });
      const status = w.find('[data-test="file-list-slow"]');
      expect(status.attributes("role")).toBe("status");
      expect(status.text()).toBe("");
      vi.advanceTimersByTime(2000);
      await nextTick();
      expect(w.find('[data-test="file-list-slow"]').text()).toContain(
        "Still waiting for the server",
      );
      await w.setProps({ loading: false });
      expect(w.find('[data-test="file-list-slow"]').exists()).toBe(false);
      w.unmount();
    } finally {
      vi.useRealTimers();
    }
  });
});
