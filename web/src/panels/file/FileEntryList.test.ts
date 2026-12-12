import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import { nextTick } from "vue";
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
    const rows = w.findAll("button[data-row]");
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
    const rows = w.findAll("button[data-row]");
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
});
