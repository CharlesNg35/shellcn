import { computed, ref, shallowRef, triggerRef, watch, type Ref } from "vue";
import { keyLabel } from "../kvValue";
import { naturalCompare } from "@/lib/naturalCompare";
import type { KVEntry, KVFolder, KVRow } from "./types";

function newFolder(prefix: string, label: string): KVFolder {
  return {
    id: `folder:${prefix}`,
    label,
    prefix,
    count: 0,
    folders: [],
    leaves: [],
  };
}

function sortedIndex(list: { label: string }[], label: string): number {
  let low = 0;
  let high = list.length;
  while (low < high) {
    const mid = (low + high) >> 1;
    if (naturalCompare(list[mid].label, label) < 0) low = mid + 1;
    else high = mid;
  }
  return low;
}

function childFolder(
  parent: KVFolder,
  label: string,
  prefix: string,
): KVFolder {
  const at = sortedIndex(parent.folders, label);
  const existing = parent.folders[at];
  if (existing?.label === label) return existing;
  const folder = newFolder(prefix, label);
  parent.folders.splice(at, 0, folder);
  return folder;
}

export interface KVTreeOptions {
  entries: Ref<KVEntry[]>;
  delimiter: Ref<string>;
  filterActive: Ref<boolean>;
}

// The namespace tree of the loaded keys, grown in place as pages land.
export function useKVTree(options: KVTreeOptions) {
  const { entries, delimiter, filterActive } = options;
  const hasTree = computed(() => delimiter.value !== "");
  const expandedKeys = ref<Record<string, boolean>>({});
  const root = shallowRef(newFolder("", ""));

  // insertKey splices one entry into the namespace tree in place so an appended
  // page costs O(depth · log n) instead of rebuilding the tree from every key. A
  // key that is also a prefix of others ("a" alongside "a:b") stays a leaf beside
  // the folder; folder and key rows are keyed distinctly so they never collide.
  // Folder counts are the number of leaf keys anywhere beneath them.
  function insertKey(entry: KVEntry): void {
    const delim = delimiter.value;
    let segments = keyLabel(entry).split(delim);
    // A leading delimiter (e.g. "/a/b") is the root, not an empty folder.
    if (segments.length > 1 && segments[0] === "") segments = segments.slice(1);
    let folder = root.value;
    let prefix = "";
    for (let i = 0; i < segments.length - 1; i++) {
      prefix = i === 0 ? segments[i] : `${prefix}${delim}${segments[i]}`;
      folder = childFolder(folder, segments[i], prefix);
      folder.count++;
    }
    const label = segments[segments.length - 1];
    folder.leaves.splice(sortedIndex(folder.leaves, label), 0, {
      label,
      entry,
    });
  }

  function insert(added: KVEntry[]): void {
    if (!hasTree.value) return;
    for (const entry of added) insertKey(entry);
    triggerRef(root);
  }

  function reset(): void {
    root.value = newFolder("", "");
  }

  function rebuild(): void {
    root.value = newFolder("", "");
    if (hasTree.value) {
      for (const entry of entries.value) insertKey(entry);
    }
    triggerRef(root);
  }

  // A filter reveals its matches by expanding every folder by default, but an
  // explicit toggle still wins so branches stay collapsible while filtering.
  function isExpanded(row: KVRow): boolean {
    return expandedKeys.value[row.id] ?? filterActive.value;
  }

  function toggle(row: KVRow): void {
    expandedKeys.value = {
      ...expandedKeys.value,
      [row.id]: !isExpanded(row),
    };
  }

  // Opens the folders above a key, so the selected key is never hidden inside
  // a collapsed branch.
  function reveal(entry: KVEntry): void {
    if (!hasTree.value) return;
    const delim = delimiter.value;
    let segments = keyLabel(entry).split(delim);
    if (segments.length > 1 && segments[0] === "") segments = segments.slice(1);
    const opened = { ...expandedKeys.value };
    let prefix = "";
    for (let i = 0; i < segments.length - 1; i++) {
      prefix = i === 0 ? segments[i] : `${prefix}${delim}${segments[i]}`;
      opened[`folder:${prefix}`] = true;
    }
    expandedKeys.value = opened;
  }

  // Only expanded branches are flattened, so a collapsed keyspace stays a
  // handful of rows no matter how many keys are in memory.
  const rows = computed<KVRow[]>(() => {
    const out: KVRow[] = [];
    const walk = (folder: KVFolder, depth: number): void => {
      for (const child of folder.folders) {
        const row: KVRow = {
          id: child.id,
          label: child.label,
          depth,
          folder: child,
        };
        out.push(row);
        if (isExpanded(row)) walk(child, depth + 1);
      }
      for (const leaf of folder.leaves) {
        out.push({
          id: `key:${leaf.entry.key}`,
          label: leaf.label,
          depth,
          entry: leaf.entry,
        });
      }
    };
    walk(root.value, 0);
    return out;
  });

  // The tree is spliced together as pages land, so a delimiter that arrives (or
  // changes) after the fact has to rebuild it from the keys already in memory.
  watch(delimiter, rebuild);

  // Toggles made under one filter state say nothing about the next one, so
  // turning the filter on or off collapses back to the default.
  watch(filterActive, () => (expandedKeys.value = {}));

  return {
    hasTree,
    rows,
    isExpanded,
    toggle,
    reveal,
    insert,
    reset,
    rebuild,
  };
}
