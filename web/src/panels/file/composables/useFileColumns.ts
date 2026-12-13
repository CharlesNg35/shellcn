import { computed, type Ref } from "vue";
import { useLocalStorage } from "@vueuse/core";
import type { FileEntry } from "@/types/projection";
import type { FileSortKey } from "../fileTypes";

export type FileColumnKey =
  "name" | "kind" | "mode" | "owner" | "modified" | "size";

export interface FileColumn {
  key: FileColumnKey;
  label: string;
  sort: FileSortKey;
  width: number;
  min: number;
  align?: "end";
  // Present only when some entry carries the value.
  when?: (e: FileEntry) => boolean;
}

const COLUMNS: Record<FileColumnKey, FileColumn> = {
  name: { key: "name", label: "Name", sort: "name", width: 320, min: 140 },
  kind: {
    key: "kind",
    label: "Kind",
    sort: "kind",
    width: 120,
    min: 70,
  },
  mode: {
    key: "mode",
    label: "Permissions",
    sort: "mode",
    width: 104,
    min: 80,
    when: (e) => Boolean(e.mode),
  },
  owner: {
    key: "owner",
    label: "Owner",
    sort: "owner",
    width: 120,
    min: 70,
    when: (e) => Boolean(e.owner),
  },
  modified: {
    key: "modified",
    label: "Modified",
    sort: "modified",
    width: 150,
    min: 90,
    align: "end",
  },
  size: {
    key: "size",
    label: "Size",
    sort: "size",
    width: 84,
    min: 60,
    align: "end",
  },
};

// The rows sit beside the scroller's vertical scrollbar.
const SCROLLBAR_GUTTER = 16;

// When the columns would overflow the list, these go first, in this order.
const DROP_ORDER: FileColumnKey[] = ["owner", "mode", "kind", "modified"];

const DEFAULT_ORDER: FileColumnKey[] = [
  "name",
  "kind",
  "mode",
  "owner",
  "modified",
  "size",
];

// Column order and widths, resizable and reorderable and remembered across
// sessions. Header and rows share one grid template so they always line up.
export function useFileColumns(
  entries: Ref<FileEntry[]>,
  containerWidth: Ref<number>,
) {
  const order = useLocalStorage<FileColumnKey[]>(
    "shellcn.files.columns.order",
    [...DEFAULT_ORDER],
  );
  const widths = useLocalStorage<Partial<Record<FileColumnKey, number>>>(
    "shellcn.files.columns.widths",
    {},
  );

  const present = computed(() => {
    const has = new Set<FileColumnKey>();
    for (const col of Object.values(COLUMNS)) {
      if (!col.when || entries.value.some(col.when)) has.add(col.key);
    }
    return has;
  });

  const columns = computed<FileColumn[]>(() => {
    const known = order.value.filter((k) => k in COLUMNS);
    const missing = DEFAULT_ORDER.filter((k) => !known.includes(k));
    let shown = [...known, ...missing]
      .map((k) => COLUMNS[k])
      .filter((c) => present.value.has(c.key))
      .map((c) => ({ ...c, width: widths.value[c.key] ?? c.width }));
    if (!containerWidth.value) return shown;
    const room = containerWidth.value - SCROLLBAR_GUTTER;
    const total = () => shown.reduce((sum, c) => sum + c.width, 0);
    for (const key of DROP_ORDER) {
      if (total() <= room) break;
      shown = shown.filter((c) => c.key !== key);
    }
    // Past the last column that can go, the name gives up width down to its
    // least, so Size stays inside a narrow pane.
    const over = total() - room;
    if (over > 0) {
      shown = shown.map((c) =>
        c.key === "name"
          ? { ...c, width: Math.max(COLUMNS.name.min, c.width - over) }
          : c,
      );
    }
    return shown;
  });

  // The name takes the spare room, its set width being its least, so a wide
  // panel shows longer names instead of a blank band after the last column.
  const template = computed(() =>
    columns.value
      .map((c) =>
        c.key === "name" ? `minmax(${c.width}px, 1fr)` : `${c.width}px`,
      )
      .join(" "),
  );

  function resize(key: FileColumnKey, width: number): void {
    const min = COLUMNS[key].min;
    widths.value = { ...widths.value, [key]: Math.max(min, Math.round(width)) };
  }

  function move(key: FileColumnKey, before: FileColumnKey | null): void {
    if (key === before) return;
    const rest = order.value.filter((k) => k !== key);
    const at = before ? rest.indexOf(before) : -1;
    order.value =
      at < 0 ? [...rest, key] : [...rest.slice(0, at), key, ...rest.slice(at)];
  }

  function reset(): void {
    order.value = [...DEFAULT_ORDER];
    widths.value = {};
  }

  return { columns, template, resize, move, reset };
}
