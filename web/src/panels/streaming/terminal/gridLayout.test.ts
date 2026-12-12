import { describe, expect, it } from "vitest";
import {
  leafNode,
  paneIds,
  removeLeaf,
  splitSpecs,
  splitTree,
  squarestDirection,
  TerminalGridDirection,
} from "./gridLayout";

const H = TerminalGridDirection.Horizontal;
const V = TerminalGridDirection.Vertical;

describe("terminal grid layout", () => {
  it("flattens repeated same-direction splits into siblings", () => {
    let tree = leafNode(1);
    tree = splitTree(tree, "pane-1", H, leafNode(2));
    tree = splitTree(tree, "pane-2", H, leafNode(3));
    expect(tree.type).toBe("split");
    expect(paneIds(tree)).toEqual(["pane-1", "pane-2", "pane-3"]);
    expect(splitSpecs(tree)).toEqual({ "split-pane-2": 3 });
  });

  it("nests a cross-direction split under the split pane", () => {
    let tree = splitTree(leafNode(1), "pane-1", H, leafNode(2));
    tree = splitTree(tree, "pane-2", V, leafNode(3));
    expect(splitSpecs(tree)).toEqual({ "split-pane-2": 2, "split-pane-3": 2 });
  });

  it("collapses a split to its last child when a pane closes", () => {
    const tree = splitTree(leafNode(1), "pane-1", H, leafNode(2));
    expect(removeLeaf(tree, "pane-1")).toEqual(leafNode(2));
    expect(removeLeaf(leafNode(1), "pane-1")).toBeNull();
  });

  it("splits along the axis that keeps panes closest to square", () => {
    expect(squarestDirection(1200, 400)).toBe(H);
    expect(squarestDirection(400, 1200)).toBe(V);
    expect(squarestDirection(0, 0)).toBe(H);
  });
});
