import { describe, expect, it } from "vitest";
import { paneIds } from "./gridLayout";
import {
  activeTab,
  addTab,
  allPanes,
  closePane,
  closeTab,
  cyclePane,
  cycleTab,
  DropSide,
  focusPane,
  freshWorkspace,
  movePane,
  resizeSplit,
  splitPane,
  toggleMaximize,
} from "./workspace";

describe("terminal workspace", () => {
  it("starts with one tab holding one pane", () => {
    const ws = freshWorkspace();
    expect(ws.tabs).toHaveLength(1);
    expect(allPanes(ws)).toEqual(["pane-1"]);
    expect(activeTab(ws).activePaneId).toBe("pane-1");
  });

  it("splits the pane and focuses the new one", () => {
    const ws = splitPane(freshWorkspace(), "pane-1", "horizontal");
    expect(allPanes(ws)).toEqual(["pane-1", "pane-2"]);
    expect(activeTab(ws).activePaneId).toBe("pane-2");
  });

  it("gives every pane of every tab a unique id", () => {
    let ws = splitPane(freshWorkspace(), "pane-1", "horizontal");
    ws = addTab(ws);
    ws = splitPane(ws, activeTab(ws).activePaneId, "vertical");
    const panes = allPanes(ws);
    expect(new Set(panes).size).toBe(panes.length);
    expect(ws.tabs).toHaveLength(2);
    expect(paneIds(activeTab(ws).layout)).toEqual(["pane-3", "pane-4"]);
  });

  it("opens a new tab after the active one and selects it", () => {
    let ws = addTab(freshWorkspace());
    ws = cycleTab(ws, -1);
    ws = addTab(ws);
    expect(ws.tabs.map((t) => t.id)).toEqual([
      "tab-pane-1",
      "tab-pane-3",
      "tab-pane-2",
    ]);
    expect(ws.activeTabId).toBe("tab-pane-3");
  });

  it("closing a pane focuses its neighbour, closing a tab's last pane closes the tab", () => {
    let ws = splitPane(freshWorkspace(), "pane-1", "horizontal");
    ws = splitPane(ws, "pane-2", "horizontal");
    ws = closePane(ws, "pane-3");
    expect(activeTab(ws).activePaneId).toBe("pane-2");
    ws = addTab(ws);
    const tabId = ws.activeTabId;
    ws = closePane(ws, activeTab(ws).activePaneId);
    expect(ws.tabs.map((t) => t.id)).not.toContain(tabId);
    expect(ws.activeTabId).toBe("tab-pane-1");
  });

  it("closing the last tab leaves a fresh one with a new pane id", () => {
    const ws = closeTab(freshWorkspace(), "tab-pane-1");
    expect(ws.tabs).toHaveLength(1);
    expect(allPanes(ws)).toEqual(["pane-2"]);
  });

  it("focuses panes across tabs and cycles within the active tab", () => {
    let ws = splitPane(freshWorkspace(), "pane-1", "horizontal");
    ws = addTab(ws);
    ws = focusPane(ws, "pane-1");
    expect(ws.activeTabId).toBe("tab-pane-1");
    ws = cyclePane(ws, 1);
    expect(activeTab(ws).activePaneId).toBe("pane-2");
    ws = cyclePane(ws, 1);
    expect(activeTab(ws).activePaneId).toBe("pane-1");
  });

  it("maximizes and restores a pane, and only when there is more than one", () => {
    let ws = toggleMaximize(freshWorkspace(), "pane-1");
    expect(activeTab(ws).maximizedPaneId).toBeNull();
    ws = splitPane(ws, "pane-1", "horizontal");
    ws = toggleMaximize(ws, "pane-1");
    expect(activeTab(ws).maximizedPaneId).toBe("pane-1");
    // Moving focus while maximized shows the newly focused pane instead.
    ws = cyclePane(ws, 1);
    expect(activeTab(ws).maximizedPaneId).toBe("pane-2");
    ws = toggleMaximize(ws, "pane-2");
    expect(activeTab(ws).maximizedPaneId).toBeNull();
  });

  it("drops saved split sizes whose split changed shape", () => {
    let ws = splitPane(freshWorkspace(), "pane-1", "horizontal");
    const splitId = activeTab(ws).layout.id;
    ws = resizeSplit(ws, ws.activeTabId, splitId, [30, 70]);
    expect(activeTab(ws).splitSizes[splitId]).toEqual([30, 70]);
    ws = splitPane(ws, "pane-2", "horizontal");
    expect(activeTab(ws).splitSizes[splitId]).toBeUndefined();
  });

  it("moves a pane beside another on the dropped side", () => {
    let ws = splitPane(freshWorkspace(), "pane-1", "horizontal");
    ws = splitPane(ws, "pane-2", "horizontal");
    ws = movePane(ws, "pane-3", "pane-1", DropSide.Left);
    expect(paneIds(activeTab(ws).layout)).toEqual([
      "pane-3",
      "pane-1",
      "pane-2",
    ]);
    ws = movePane(ws, "pane-3", "pane-2", DropSide.Bottom);
    const layout = activeTab(ws).layout;
    expect(paneIds(layout)).toEqual(["pane-1", "pane-2", "pane-3"]);
    expect(layout.type === "split" && layout.children[1].type).toBe("split");
    const ids = JSON.stringify(layout).match(/split-[\w-]+/g) ?? [];
    expect(new Set(ids).size).toBe(ids.length);
  });

  it("ignores moves onto itself or across tabs", () => {
    let ws = splitPane(freshWorkspace(), "pane-1", "horizontal");
    expect(movePane(ws, "pane-1", "pane-1", DropSide.Right)).toBe(ws);
    ws = addTab(ws);
    expect(movePane(ws, "pane-3", "pane-1", DropSide.Right)).toBe(ws);
  });
});
