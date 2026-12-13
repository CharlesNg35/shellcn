import type {
  ConnectionFolderNode,
  ConnectionNode,
  ConnectionTreeItem,
} from "../connectionTree";
import type { ConnectionFolder, ConnectionSummary } from "@/types/projection";

// pos and size are the row's 1-based position among its siblings and the
// sibling count, for aria-posinset and aria-setsize: a virtual list only has
// a window of rows in the DOM, so assistive tech cannot count them itself.
interface RowPlace {
  pos: number;
  size: number;
}

export interface FolderRow extends RowPlace {
  kind: "folder";
  key: string;
  depth: 0;
  folder: ConnectionFolderNode;
  count: number;
  expanded: boolean;
}

export interface ConnectionRow extends RowPlace {
  kind: "connection";
  key: string;
  depth: 0 | 1;
  connection: ConnectionSummary;
  folderId?: string;
}

export type SidebarRow = FolderRow | ConnectionRow;

export interface LayoutItem {
  connectionId: string;
  folderId?: string;
  sortOrder: number;
}

export interface LayoutFolder {
  folderId: string;
  parentId?: string;
  sortOrder: number;
}

export interface TreeFilter {
  query: string;
  activeOnly: boolean;
  isConnected: (id: string) => boolean;
  searchText?: (connection: ConnectionSummary) => string;
}

function itemSortOrder(item: ConnectionTreeItem): number {
  if (item.kind === "folder") return item.sortOrder;
  return item.connection.sortOrder ?? Number.MAX_SAFE_INTEGER;
}

function itemLabel(item: ConnectionTreeItem): string {
  return item.kind === "folder" ? item.name : item.connection.name;
}

function sortTree(items: ConnectionTreeItem[]): ConnectionTreeItem[] {
  items.sort(
    (a, b) =>
      itemSortOrder(a) - itemSortOrder(b) ||
      itemLabel(a).localeCompare(itemLabel(b)),
  );
  for (const item of items) {
    if (item.kind === "folder") sortTree(item.children);
  }
  return items;
}

function matches(
  connection: ConnectionSummary,
  terms: string[],
  searchText?: (connection: ConnectionSummary) => string,
): boolean {
  if (!terms.length) return true;
  const haystack = (
    searchText?.(connection) ?? `${connection.name} ${connection.protocol}`
  ).toLowerCase();
  return terms.every((term) => haystack.includes(term));
}

// Folders are kept at the root: the sidebar is exactly two levels deep.
export function buildConnectionTree(
  connections: ConnectionSummary[],
  folders: ConnectionFolder[],
  filter: TreeFilter,
): ConnectionTreeItem[] {
  const terms = filter.query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const nodeById = new Map<string, ConnectionFolderNode>();
  for (const folder of folders) {
    nodeById.set(folder.id, { ...folder, kind: "folder", children: [] });
  }
  const roots: ConnectionTreeItem[] = [];
  for (const connection of connections) {
    if (!matches(connection, terms, filter.searchText)) continue;
    if (filter.activeOnly && !filter.isConnected(connection.id)) continue;
    const item: ConnectionNode = { kind: "connection", connection };
    const folder = connection.folderId
      ? nodeById.get(connection.folderId)
      : undefined;
    if (folder) folder.children.push(item);
    else roots.push(item);
  }
  const filtering = terms.length > 0 || filter.activeOnly;
  for (const node of nodeById.values()) {
    if (!filtering || node.children.length) roots.push(node);
  }
  return sortTree(roots);
}

function folderCount(folder: ConnectionFolderNode): number {
  return folder.children.filter((c) => c.kind === "connection").length;
}

// The rows the list renders, in order. A rail shows folders and root
// connections only; a folder's children appear while it is expanded.
export function flattenRows(
  tree: ConnectionTreeItem[],
  isExpanded: (folderId: string) => boolean,
  rail = false,
): SidebarRow[] {
  const rows: SidebarRow[] = [];
  const size = tree.length;
  for (const [index, item] of tree.entries()) {
    const pos = index + 1;
    if (item.kind === "connection") {
      rows.push({
        kind: "connection",
        key: `c:${item.connection.id}`,
        depth: 0,
        connection: item.connection,
        pos,
        size,
      });
      continue;
    }
    const expanded = !rail && isExpanded(item.id);
    rows.push({
      kind: "folder",
      key: `f:${item.id}`,
      depth: 0,
      folder: item,
      count: folderCount(item),
      expanded,
      pos,
      size,
    });
    if (!expanded) continue;
    const children = item.children.filter((c) => c.kind === "connection");
    for (const [childIndex, child] of children.entries()) {
      if (child.kind !== "connection") continue;
      rows.push({
        kind: "connection",
        key: `c:${child.connection.id}`,
        depth: 1,
        connection: child.connection,
        folderId: item.id,
        pos: childIndex + 1,
        size: children.length,
      });
    }
  }
  return rows;
}

function cloneTree(tree: ConnectionTreeItem[]): ConnectionTreeItem[] {
  return tree.map((item) =>
    item.kind === "folder" ? { ...item, children: [...item.children] } : item,
  );
}

function removeConnection(
  tree: ConnectionTreeItem[],
  id: string,
): ConnectionNode | undefined {
  for (let i = 0; i < tree.length; i++) {
    const item = tree[i]!;
    if (item.kind === "connection" && item.connection.id === id) {
      tree.splice(i, 1);
      return item;
    }
    if (item.kind === "folder") {
      const idx = item.children.findIndex(
        (c) => c.kind === "connection" && c.connection.id === id,
      );
      if (idx >= 0) return item.children.splice(idx, 1)[0] as ConnectionNode;
    }
  }
  return undefined;
}

function rootIndexOf(tree: ConnectionTreeItem[], row: SidebarRow): number {
  return tree.findIndex((item) =>
    row.kind === "folder"
      ? item.kind === "folder" && item.id === row.folder.id
      : item.kind === "connection" && item.connection.id === row.connection.id,
  );
}

function folderOf(
  tree: ConnectionTreeItem[],
  id: string,
): ConnectionFolderNode | undefined {
  return tree.find(
    (item): item is ConnectionFolderNode =>
      item.kind === "folder" && item.id === id,
  );
}

// Applies a drag from one rendered row index to another. The row that ends up
// right above the dropped row decides where it lands: an expanded folder takes
// it as its first child, a folder child keeps it in that folder, anything else
// leaves it at the root. A folder always lands at the root, after the block
// it was dropped into.
export function moveRow(
  tree: ConnectionTreeItem[],
  rows: SidebarRow[],
  from: number,
  to: number,
): ConnectionTreeItem[] {
  const dragged = rows[from];
  if (!dragged || from === to) return tree;
  const order = [...rows];
  order.splice(from, 1);
  order.splice(to, 0, dragged);
  const next = cloneTree(tree);
  const prev = to > 0 ? order[to - 1] : undefined;

  if (dragged.kind === "folder") {
    const idx = rootIndexOf(next, dragged);
    const [folder] = next.splice(idx, 1);
    let anchor: SidebarRow | undefined;
    for (let i = to - 1; i >= 0; i--) {
      if (order[i]!.depth === 0) {
        anchor = order[i];
        break;
      }
    }
    const at = anchor ? rootIndexOf(next, anchor) + 1 : 0;
    next.splice(at, 0, folder!);
    return next;
  }

  const node = removeConnection(next, dragged.connection.id);
  if (!node) return tree;
  if (!prev) {
    next.unshift(node);
  } else if (prev.kind === "folder" && prev.expanded) {
    folderOf(next, prev.folder.id)?.children.unshift(node);
  } else if (prev.kind === "connection" && prev.folderId) {
    const folder = folderOf(next, prev.folderId);
    const idx =
      folder?.children.findIndex(
        (c) =>
          c.kind === "connection" && c.connection.id === prev.connection.id,
      ) ?? -1;
    folder?.children.splice(idx + 1, 0, node);
  } else {
    next.splice(rootIndexOf(next, prev) + 1, 0, node);
  }
  return next;
}

export function collectLayout(tree: ConnectionTreeItem[]): {
  items: LayoutItem[];
  folders: LayoutFolder[];
} {
  const items: LayoutItem[] = [];
  const folders: LayoutFolder[] = [];
  tree.forEach((item, index) => {
    if (item.kind === "connection") {
      items.push({ connectionId: item.connection.id, sortOrder: index });
      return;
    }
    folders.push({ folderId: item.id, parentId: undefined, sortOrder: index });
    item.children.forEach((child, childIndex) => {
      if (child.kind !== "connection") return;
      items.push({
        connectionId: child.connection.id,
        folderId: item.id,
        sortOrder: childIndex,
      });
    });
  });
  return { items, folders };
}
