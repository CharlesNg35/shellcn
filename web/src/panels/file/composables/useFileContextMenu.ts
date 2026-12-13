import { ref } from "vue";
import type { MenuItem } from "primevue/menuitem";
import type { FileEntry } from "@/types/projection";

export interface FileMenuHandlers {
  open: (entry: FileEntry) => void;
  download?: (entry: FileEntry) => void;
  rename?: (entry: FileEntry) => void;
  remove?: (entry: FileEntry) => void;
  copyPath: (entry: FileEntry) => void;
}

// Groups of related commands; a shared resource context menu can take these
// sections as they are, and this panel joins them with separators.
export function fileMenuSections(
  entry: FileEntry,
  h: FileMenuHandlers,
): MenuItem[][] {
  const primary: MenuItem[] = [
    {
      label: entry.isDir ? "Open" : "Preview",
      icon: entry.isDir ? "folder-open" : "eye",
      command: () => h.open(entry),
    },
  ];
  if (!entry.isDir && h.download)
    primary.push({
      label: "Download",
      icon: "download",
      command: () => h.download!(entry),
    });
  const edit: MenuItem[] = [];
  if (h.rename)
    edit.push({
      label: "Rename",
      icon: "pencil",
      command: () => h.rename!(entry),
    });
  edit.push({
    label: "Copy path",
    icon: "clipboard-copy",
    command: () => h.copyPath(entry),
  });
  const danger: MenuItem[] = h.remove
    ? [
        {
          label: "Delete",
          icon: "trash-2",
          class: "text-red-600 dark:text-red-400",
          command: () => h.remove!(entry),
        },
      ]
    : [];
  return [primary, edit, danger].filter((s) => s.length);
}

export function joinSections(sections: MenuItem[][]): MenuItem[] {
  return sections.flatMap((s, i) =>
    i === 0 ? s : [{ separator: true } as MenuItem, ...s],
  );
}

export function useFileContextMenu(handlers: () => FileMenuHandlers) {
  const items = ref<MenuItem[]>([]);
  const target = ref<FileEntry | null>(null);

  function build(entry: FileEntry): void {
    target.value = entry;
    items.value = joinSections(fileMenuSections(entry, handlers()));
  }

  return { items, target, build };
}
