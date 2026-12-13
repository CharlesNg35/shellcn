import {
  leafNode,
  paneIds,
  removeLeaf,
  splitSpecs,
  splitTree,
  type TerminalGridDirection,
  type TerminalGridLayoutNode,
} from "./gridLayout";

export const DEFAULT_MAX_PANES = 16;

export interface WorkspaceTabView {
  id: string;
  title: string;
  panes: number;
  tone: "ok" | "pending" | "down";
}

export const PANE_DRAG_TYPE = "application/x-shellcn-terminal-pane";

// One terminal tab: a split layout of panes, each pane its own stream session.
export interface TerminalTab {
  id: string;
  layout: TerminalGridLayoutNode;
  activePaneId: string;
  splitSizes: Record<string, number[]>;
  // A maximized pane fills the tab until restored; the layout is kept.
  maximizedPaneId: string | null;
}

export interface TerminalWorkspace {
  seq: number;
  tabs: TerminalTab[];
  activeTabId: string;
}

function nextPane(ws: TerminalWorkspace): [TerminalWorkspace, string] {
  const seq = ws.seq + 1;
  return [{ ...ws, seq }, leafNode(seq).id];
}

function newTab(paneId: string): TerminalTab {
  return {
    id: `tab-${paneId}`,
    layout: { type: "leaf", id: paneId },
    activePaneId: paneId,
    splitSizes: {},
    maximizedPaneId: null,
  };
}

export function freshWorkspace(seq = 0): TerminalWorkspace {
  const [ws, paneId] = nextPane({ seq, tabs: [], activeTabId: "" });
  const tab = newTab(paneId);
  return { ...ws, tabs: [tab], activeTabId: tab.id };
}

export function activeTab(ws: TerminalWorkspace): TerminalTab {
  return ws.tabs.find((tab) => tab.id === ws.activeTabId) ?? ws.tabs[0];
}

export function allPanes(ws: TerminalWorkspace): string[] {
  return ws.tabs.flatMap((tab) => paneIds(tab.layout));
}

export function tabOf(
  ws: TerminalWorkspace,
  paneId: string,
): TerminalTab | undefined {
  return ws.tabs.find((tab) => paneIds(tab.layout).includes(paneId));
}

function updateTab(
  ws: TerminalWorkspace,
  tabId: string,
  change: (tab: TerminalTab) => TerminalTab,
): TerminalWorkspace {
  return {
    ...ws,
    tabs: ws.tabs.map((tab) => (tab.id === tabId ? change(tab) : tab)),
  };
}

// Sizes saved for a split that no longer has the same number of children are
// dropped, so a reshaped split starts even instead of reusing stale ratios.
function pruneSizes(tab: TerminalTab): TerminalTab {
  const specs = splitSpecs(tab.layout);
  const splitSizes = Object.fromEntries(
    Object.entries(tab.splitSizes).filter(
      ([id, sizes]) => specs[id] === sizes.length,
    ),
  );
  return { ...tab, splitSizes };
}

export function addTab(ws: TerminalWorkspace): TerminalWorkspace {
  const [next, paneId] = nextPane(ws);
  const tab = newTab(paneId);
  const at = ws.tabs.findIndex((t) => t.id === ws.activeTabId);
  const tabs = [...next.tabs];
  tabs.splice(at < 0 ? tabs.length : at + 1, 0, tab);
  return { ...next, tabs, activeTabId: tab.id };
}

export function selectTab(
  ws: TerminalWorkspace,
  tabId: string,
): TerminalWorkspace {
  return ws.tabs.some((tab) => tab.id === tabId)
    ? { ...ws, activeTabId: tabId }
    : ws;
}

export function cycleTab(
  ws: TerminalWorkspace,
  step: number,
): TerminalWorkspace {
  const index = ws.tabs.findIndex((tab) => tab.id === ws.activeTabId);
  const next = ws.tabs[(index + step + ws.tabs.length) % ws.tabs.length];
  return { ...ws, activeTabId: next.id };
}

// Closing the last tab leaves a fresh one, so the panel is never empty.
export function closeTab(
  ws: TerminalWorkspace,
  tabId: string,
): TerminalWorkspace {
  const index = ws.tabs.findIndex((tab) => tab.id === tabId);
  if (index < 0) return ws;
  const tabs = ws.tabs.filter((tab) => tab.id !== tabId);
  if (!tabs.length) return freshWorkspace(ws.seq);
  const activeTabId =
    ws.activeTabId === tabId
      ? tabs[Math.min(index, tabs.length - 1)].id
      : ws.activeTabId;
  return { ...ws, tabs, activeTabId };
}

export function splitPane(
  ws: TerminalWorkspace,
  paneId: string,
  direction: TerminalGridDirection,
): TerminalWorkspace {
  const owner = tabOf(ws, paneId);
  if (!owner) return ws;
  const [next, newId] = nextPane(ws);
  return updateTab(next, owner.id, (tab) =>
    pruneSizes({
      ...tab,
      layout: splitTree(tab.layout, paneId, direction, leafNode(next.seq)),
      activePaneId: newId,
      maximizedPaneId: null,
    }),
  );
}

// Closing a tab's last pane closes the tab.
export function closePane(
  ws: TerminalWorkspace,
  paneId: string,
): TerminalWorkspace {
  const owner = tabOf(ws, paneId);
  if (!owner) return ws;
  const layout = removeLeaf(owner.layout, paneId);
  if (!layout) return closeTab(ws, owner.id);
  const before = paneIds(owner.layout);
  const after = paneIds(layout);
  const index = before.indexOf(paneId);
  const activePaneId = after.includes(owner.activePaneId)
    ? owner.activePaneId
    : after[Math.min(index, after.length - 1)];
  return updateTab(ws, owner.id, (tab) =>
    pruneSizes({
      ...tab,
      layout,
      activePaneId,
      maximizedPaneId:
        tab.maximizedPaneId === paneId ? null : tab.maximizedPaneId,
    }),
  );
}

export function focusPane(
  ws: TerminalWorkspace,
  paneId: string,
): TerminalWorkspace {
  const owner = tabOf(ws, paneId);
  if (!owner) return ws;
  const next = updateTab(ws, owner.id, (tab) => ({
    ...tab,
    activePaneId: paneId,
    maximizedPaneId:
      tab.maximizedPaneId && tab.maximizedPaneId !== paneId
        ? paneId
        : tab.maximizedPaneId,
  }));
  return { ...next, activeTabId: owner.id };
}

export function cyclePane(
  ws: TerminalWorkspace,
  step: number,
): TerminalWorkspace {
  const tab = activeTab(ws);
  const list = paneIds(tab.layout);
  const index = list.indexOf(tab.activePaneId);
  return focusPane(ws, list[(index + step + list.length) % list.length]);
}

export function toggleMaximize(
  ws: TerminalWorkspace,
  paneId: string,
): TerminalWorkspace {
  const owner = tabOf(ws, paneId);
  if (!owner || paneIds(owner.layout).length < 2) return ws;
  return updateTab(ws, owner.id, (tab) => ({
    ...tab,
    activePaneId: paneId,
    maximizedPaneId: tab.maximizedPaneId === paneId ? null : paneId,
  }));
}

export function resizeSplit(
  ws: TerminalWorkspace,
  tabId: string,
  splitId: string,
  sizes: number[],
): TerminalWorkspace {
  return updateTab(ws, tabId, (tab) => ({
    ...tab,
    splitSizes: { ...tab.splitSizes, [splitId]: sizes },
  }));
}

// Moves a pane next to another one: dropped on the target's left/right/top/bottom
// half it becomes that side's neighbour. Both must be in the same tab.
export const DropSide = {
  Left: "left",
  Right: "right",
  Top: "top",
  Bottom: "bottom",
} as const;
export type DropSide = (typeof DropSide)[keyof typeof DropSide];

export function movePane(
  ws: TerminalWorkspace,
  paneId: string,
  targetId: string,
  side: DropSide,
): TerminalWorkspace {
  const owner = tabOf(ws, paneId);
  if (!owner || paneId === targetId || tabOf(ws, targetId) !== owner) return ws;
  const without = removeLeaf(owner.layout, paneId);
  if (!without) return ws;
  const seq = ws.seq + 1;
  const direction =
    side === DropSide.Left || side === DropSide.Right
      ? "horizontal"
      : "vertical";
  const before = side === DropSide.Left || side === DropSide.Top;
  const moved = splitTree(
    without,
    targetId,
    direction,
    { type: "leaf", id: paneId },
    `split-${seq}`,
  );
  const layout = before ? swapSiblings(moved, targetId, paneId) : moved;
  return updateTab({ ...ws, seq }, owner.id, (tab) =>
    pruneSizes({ ...tab, layout, activePaneId: paneId, maximizedPaneId: null }),
  );
}

function swapSiblings(
  node: TerminalGridLayoutNode,
  a: string,
  b: string,
): TerminalGridLayoutNode {
  if (node.type === "leaf") return node;
  const ids = node.children.map((child) => child.id);
  const ia = ids.indexOf(a);
  const ib = ids.indexOf(b);
  if (ia >= 0 && ib >= 0) {
    const children = [...node.children];
    [children[ia], children[ib]] = [children[ib], children[ia]];
    return { ...node, children };
  }
  return {
    ...node,
    children: node.children.map((child) => swapSiblings(child, a, b)),
  };
}
