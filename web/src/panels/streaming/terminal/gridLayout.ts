export const TerminalGridDirection = {
  Horizontal: "horizontal",
  Vertical: "vertical",
} as const;
export type TerminalGridDirection =
  (typeof TerminalGridDirection)[keyof typeof TerminalGridDirection];

export type TerminalGridLayoutNode =
  | { type: "leaf"; id: string }
  | {
      type: "split";
      id: string;
      direction: TerminalGridDirection;
      children: TerminalGridLayoutNode[];
    };

export function leafNode(seq: number): TerminalGridLayoutNode {
  return { type: "leaf", id: `pane-${seq}` };
}

export function paneIds(node: TerminalGridLayoutNode): string[] {
  if (node.type === "leaf") return [node.id];
  return node.children.flatMap((child) => paneIds(child));
}

export function splitSpecs(
  node: TerminalGridLayoutNode,
): Record<string, number> {
  if (node.type === "leaf") return {};
  return Object.assign(
    { [node.id]: node.children.length },
    ...node.children.map((child) => splitSpecs(child)),
  );
}

// Same-direction splits collapse into one, so repeated "split right" keeps the
// panes as siblings of a single row instead of an ever-deeper tree.
export function normalizeSplit(
  node: TerminalGridLayoutNode,
): TerminalGridLayoutNode {
  if (node.type === "leaf") return node;
  const children = node.children
    .map((child) => normalizeSplit(child))
    .flatMap((child) =>
      child.type === "split" && child.direction === node.direction
        ? child.children
        : [child],
    );
  if (children.length === 1) return children[0];
  return { ...node, children };
}

export function splitTree(
  node: TerminalGridLayoutNode,
  paneId: string,
  direction: TerminalGridDirection,
  next: TerminalGridLayoutNode,
): TerminalGridLayoutNode {
  if (node.type === "leaf") {
    if (node.id !== paneId) return node;
    return {
      type: "split",
      id: `split-${next.id}`,
      direction,
      children: [node, next],
    };
  }
  return normalizeSplit({
    ...node,
    children: node.children.map((child) =>
      splitTree(child, paneId, direction, next),
    ),
  });
}

export function removeLeaf(
  node: TerminalGridLayoutNode,
  paneId: string,
): TerminalGridLayoutNode | null {
  if (node.type === "leaf") return node.id === paneId ? null : node;
  const children = node.children.flatMap((child) => {
    const next = removeLeaf(child, paneId);
    return next ? [next] : [];
  });
  if (children.length === 0) return null;
  if (children.length === 1) return children[0];
  return normalizeSplit({ ...node, children });
}

function aspectRatio(width: number, height: number): number {
  const min = Math.max(1, Math.min(width, height));
  return Math.max(width, height) / min;
}

// Splits along the axis that leaves both halves closest to square.
export function squarestDirection(
  width: number,
  height: number,
): TerminalGridDirection {
  if (width <= 0 || height <= 0) return TerminalGridDirection.Horizontal;
  return aspectRatio(width / 2, height) <= aspectRatio(width, height / 2)
    ? TerminalGridDirection.Horizontal
    : TerminalGridDirection.Vertical;
}
