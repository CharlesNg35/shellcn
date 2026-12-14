// How far each tree level indents, and the room the chevron takes before the
// first cell's text.
export const TREE_INDENT_PX = 16;
export const TREE_TOGGLE_PX = 20;

export function treeCellPadding(level: number): string {
  return `calc(var(--grid-px, 1rem) + ${(level - 1) * TREE_INDENT_PX + TREE_TOGGLE_PX}px)`;
}
