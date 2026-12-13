import { ref } from "vue";
import type { MenuItem } from "primevue/menuitem";
import type { FileEntry } from "@/types/projection";
import { useResourceContextMenu } from "../../shared/useResourceContextMenu";

export interface FileMenuHandlers {
  open: (entry: FileEntry) => void;
  download?: (entry: FileEntry) => void;
  rename?: (entry: FileEntry) => void;
  remove?: (entry: FileEntry) => void;
  copyPath: (entry: FileEntry) => void;
  properties?: (entry: FileEntry) => void;
  shareLink?: (entry: FileEntry) => void;
}

function icon(value: string) {
  return { type: "lucide" as const, value };
}

export function fileMenuSections(
  entry: FileEntry,
  h: FileMenuHandlers,
): MenuItem[][] {
  const primary: MenuItem[] = [
    {
      key: "open",
      label: entry.isDir ? "Open" : "Preview",
      appIcon: icon(entry.isDir ? "folder-open" : "eye"),
      command: () => h.open(entry),
    },
  ];
  if (!entry.isDir && h.download)
    primary.push({
      key: "download",
      label: "Download",
      appIcon: icon("download"),
      command: () => h.download!(entry),
    });
  if (!entry.isDir && h.shareLink)
    primary.push({
      key: "share-link",
      label: "Share link…",
      appIcon: icon("share-2"),
      command: () => h.shareLink!(entry),
    });
  const edit: MenuItem[] = [];
  if (h.rename)
    edit.push({
      key: "rename",
      label: "Rename",
      appIcon: icon("pencil"),
      shortcut: "F2",
      command: () => h.rename!(entry),
    });
  edit.push({
    key: "copy-path",
    label: "Copy path",
    appIcon: icon("clipboard-copy"),
    command: () => h.copyPath(entry),
  });
  if (h.properties)
    edit.push({
      key: "properties",
      label: "Properties",
      appIcon: icon("info"),
      shortcut: "Alt+Enter",
      command: () => h.properties!(entry),
    });
  const danger: MenuItem[] = h.remove
    ? [
        {
          key: "delete",
          label: "Delete",
          appIcon: icon("trash-2"),
          class: "text-red-600 dark:text-red-400",
          shortcut: "Del",
          command: () => h.remove!(entry),
        },
      ]
    : [];
  return [primary, edit, danger];
}

// File entries carry no manifest actions, so the shared menu renders only the
// panel's own sections; it still owns layout, keyboard anchoring and styling.
export function useFileContextMenu(
  connectionId: () => string,
  handlers: () => FileMenuHandlers,
) {
  const menu = useResourceContextMenu({ connectionId, actions: () => [] });
  const items = ref<MenuItem[]>([]);
  const target = ref<FileEntry | null>(null);

  function build(entry: FileEntry): void {
    target.value = entry;
    items.value = menu.model([], fileMenuSections(entry, handlers()));
  }

  return { menu, items, target, build };
}
