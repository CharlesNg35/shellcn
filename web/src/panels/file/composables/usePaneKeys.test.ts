import { describe, expect, it, vi } from "vitest";
import { usePaneKeys } from "./usePaneKeys";

function setup(dual: boolean, mac = false) {
  const handlers = {
    editPath: vi.fn(),
    toggleDual: vi.fn(),
    back: vi.fn(),
    forward: vi.fn(),
    up: vi.fn(),
    properties: vi.fn(),
    switchPane: vi.fn(() => dual),
  };
  return { handlers, onKeydown: usePaneKeys(handlers, mac) };
}

function press(init: KeyboardEventInit): KeyboardEvent {
  return new KeyboardEvent("keydown", { cancelable: true, ...init });
}

describe("usePaneKeys", () => {
  it("switches panes with F6 and Ctrl+Tab when there are two", () => {
    const { handlers, onKeydown } = setup(true);
    const f6 = press({ key: "F6" });
    onKeydown(f6);
    const ctrlTab = press({ key: "Tab", ctrlKey: true });
    onKeydown(ctrlTab);
    expect(handlers.switchPane).toHaveBeenCalledTimes(2);
    expect(f6.defaultPrevented).toBe(true);
    expect(ctrlTab.defaultPrevented).toBe(true);
  });

  it("leaves F6 and Ctrl+Tab to the browser and the tab strip with one pane", () => {
    const { onKeydown } = setup(false);
    const f6 = press({ key: "F6" });
    onKeydown(f6);
    const ctrlTab = press({ key: "Tab", ctrlKey: true });
    onKeydown(ctrlTab);
    expect(f6.defaultPrevented).toBe(false);
    expect(ctrlTab.defaultPrevented).toBe(false);
  });

  it("does not take a plain Tab", () => {
    const { handlers, onKeydown } = setup(true);
    const tab = press({ key: "Tab" });
    onKeydown(tab);
    expect(handlers.switchPane).not.toHaveBeenCalled();
    expect(tab.defaultPrevented).toBe(false);
  });

  it("edits the path with the platform's modifier only", () => {
    const pc = setup(false);
    pc.onKeydown(press({ key: "l", metaKey: true }));
    expect(pc.handlers.editPath).not.toHaveBeenCalled();
    pc.onKeydown(press({ key: "l", ctrlKey: true }));
    expect(pc.handlers.editPath).toHaveBeenCalledTimes(1);

    const mac = setup(false, true);
    mac.onKeydown(press({ key: "l", ctrlKey: true }));
    expect(mac.handlers.editPath).not.toHaveBeenCalled();
    mac.onKeydown(press({ key: "l", metaKey: true }));
    expect(mac.handlers.editPath).toHaveBeenCalledTimes(1);
  });
});
