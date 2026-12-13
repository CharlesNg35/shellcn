import type { MenuItem } from "primevue/menuitem";
import type { Column as ColumnSpec, SortKey } from "@/types/projection";

export interface HeaderMenuDeps {
  sortOf: (key: string) => SortKey | undefined;
  setSort: (key: string, dir: "asc" | "desc" | null) => void;
  filtered: (key: string) => boolean;
  openFilter: (event: Event, col: ColumnSpec, anchor: HTMLElement) => void;
  visibleKeys: string[];
  layout: {
    isPinned: (key: string) => boolean;
    togglePin: (key: string) => void;
    shift: (key: string, by: -1 | 1) => void;
    autoFit: (key: string) => void;
    hide: (key: string) => void;
  };
}

// headerMenuItems is a column header's menu: sort and filter where the column
// allows them, then pin, move, fit and hide.
export function headerMenuItems(
  col: ColumnSpec,
  anchor: HTMLElement,
  d: HeaderMenuDeps,
): MenuItem[] {
  const current = d.sortOf(col.key);
  const items: MenuItem[] = [];
  if (col.sortable) {
    items.push(
      {
        label: "Sort ascending",
        icon: "arrow-up-narrow-wide",
        disabled: current && !current.desc,
        command: () => d.setSort(col.key, "asc"),
      },
      {
        label: "Sort descending",
        icon: "arrow-down-wide-narrow",
        disabled: current?.desc === true,
        command: () => d.setSort(col.key, "desc"),
      },
    );
    if (current)
      items.push({
        label: "Clear sort",
        icon: "x",
        command: () => d.setSort(col.key, null),
      });
  }
  if (col.filterable)
    items.push({
      label: d.filtered(col.key) ? "Edit filter…" : "Filter…",
      icon: "filter",
      command: ({ originalEvent }) => d.openFilter(originalEvent, col, anchor),
    });
  if (items.length) items.push({ separator: true });
  const index = d.visibleKeys.indexOf(col.key);
  const pinned = d.layout.isPinned(col.key);
  items.push(
    {
      label: pinned ? "Unpin column" : "Pin column",
      icon: pinned ? "pin-off" : "pin",
      command: () => d.layout.togglePin(col.key),
    },
    {
      label: "Move left",
      icon: "arrow-left",
      disabled: index <= 0,
      command: () => d.layout.shift(col.key, -1),
    },
    {
      label: "Move right",
      icon: "arrow-right",
      disabled: index < 0 || index >= d.visibleKeys.length - 1,
      command: () => d.layout.shift(col.key, 1),
    },
    {
      label: "Fit to content",
      icon: "move-horizontal",
      command: () => d.layout.autoFit(col.key),
    },
    {
      label: "Hide column",
      icon: "eye-off",
      disabled: d.visibleKeys.length <= 1,
      command: () => d.layout.hide(col.key),
    },
  );
  return items;
}
