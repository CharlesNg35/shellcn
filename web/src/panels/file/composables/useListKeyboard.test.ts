import { describe, expect, it, vi } from "vitest";
import { ref } from "vue";
import type { FileEntry } from "@/types/projection";
import { useListKeyboard } from "./useListKeyboard";

const entries: FileEntry[] = ["bin", "boot", "etc", "home", "var"].map(
  (name) => ({ name, path: `/${name}`, isDir: true }),
);

function key(k: string, mods: Partial<KeyboardEvent> = {}): KeyboardEvent {
  return new KeyboardEvent("keydown", { key: k, ...mods });
}

function setup() {
  const list = ref(entries);
  const kb = useListKeyboard(list);
  return { kb };
}

describe("useListKeyboard", () => {
  it("moves with arrows, Home, End and pages, clamped to the list", () => {
    const { kb } = setup();
    expect(kb.handle(key("ArrowDown"), 0)).toEqual({ kind: "focus", index: 1 });
    expect(kb.handle(key("ArrowUp"), 0)).toEqual({ kind: "focus", index: 0 });
    expect(kb.handle(key("End"), 1)).toEqual({ kind: "focus", index: 4 });
    expect(kb.handle(key("Home"), 3)).toEqual({ kind: "focus", index: 0 });
    expect(kb.handle(key("PageDown"), 2)).toEqual({ kind: "focus", index: 4 });
  });

  it("opens with Enter and goes up with Backspace", () => {
    const { kb } = setup();
    expect(kb.handle(key("Enter"), 2)).toEqual({ kind: "open", index: 2 });
    expect(kb.handle(key("Backspace"), 2)).toEqual({ kind: "up" });
  });

  it("selects a range with Shift and everything with Ctrl or Cmd+A", () => {
    const { kb } = setup();
    kb.handle(key(" "), 1);
    expect(kb.handle(key("ArrowDown", { shiftKey: true }), 1)).toEqual({
      kind: "range",
      index: 2,
      paths: ["/boot", "/etc"],
    });
    expect(kb.handle(key("ArrowDown", { shiftKey: true }), 2)).toEqual({
      kind: "range",
      index: 3,
      paths: ["/boot", "/etc", "/home"],
    });
    expect(kb.handle(key("a", { ctrlKey: true }), 0)).toEqual({
      kind: "all",
    });
    expect(kb.handle(key("a", { metaKey: true }), 0)).toEqual({ kind: "all" });
  });

  it("toggles with Space and extends from the last toggled row", () => {
    const { kb } = setup();
    expect(kb.handle(key(" "), 3)).toEqual({ kind: "toggle", index: 3 });
    expect(kb.rangeTo(1)).toEqual(["/boot", "/etc", "/home"]);
  });

  it("jumps by typed prefix and resets the prefix after a pause", () => {
    vi.useFakeTimers();
    const { kb } = setup();
    expect(kb.handle(key("h"), 0)).toEqual({ kind: "focus", index: 3 });
    expect(kb.handle(key("b"), 3)).toEqual({ kind: "focus", index: 3 });
    vi.advanceTimersByTime(1000);
    expect(kb.handle(key("b"), 3)).toEqual({ kind: "focus", index: 0 });
    expect(kb.handle(key("o"), 0)).toEqual({ kind: "focus", index: 1 });
    vi.useRealTimers();
  });

  it("leaves other keys and modified keys to the browser", () => {
    const { kb } = setup();
    expect(kb.handle(key("Tab"), 0)).toBeNull();
    expect(kb.handle(key("r", { ctrlKey: true }), 0)).toBeNull();
    expect(kb.handle(key("F5"), 0)).toBeNull();
  });

  it("types names with spaces once a prefix is being typed", () => {
    const list = ref<FileEntry[]>([
      { name: "my docs", path: "/my docs", isDir: true },
      { name: "my music", path: "/my music", isDir: true },
      { name: "zed", path: "/zed", isDir: true },
    ]);
    const kb = useListKeyboard(list);
    kb.handle(key("m"), 2);
    kb.handle(key("y"), 0);
    expect(kb.handle(key(" "), 0)).toEqual({ kind: "focus", index: 0 });
    expect(kb.handle(key("m"), 0)).toEqual({ kind: "focus", index: 1 });
    kb.handle(key("z"), 1);
    expect(kb.handle(key(" "), 2)).toEqual({ kind: "toggle", index: 2 });
  });

  it("maps F2 to rename and Delete to delete", () => {
    const { kb } = setup();
    expect(kb.handle(key("F2"), 1)).toEqual({ kind: "rename", index: 1 });
    expect(kb.handle(key("Delete"), 1)).toEqual({ kind: "delete", index: 1 });
  });
});
