import { useRouter } from "vue-router";
import type { MenuItem } from "primevue/menuitem";
import { ApiError } from "../api/client";
import { connectionsApi } from "../api/connections";
import { useAuthStore } from "../stores/auth";
import { useConnectionsStore } from "../stores/connections";
import { useConnectionDialogsStore } from "../stores/connectionDialogs";
import { useConnectionSessionsStore } from "../stores/connectionSessions";
import { useWorkspaceStore } from "../stores/workspace";
import { clearGraphPositions } from "../stores/graphPositions";
import { useDisconnectConfirm } from "../panels/core/closeGuard";
import { useConfirmAction } from "./useConfirmAction";
import { useNotify } from "./useNotify";
import type { ConnectionSummary } from "../types/projection";

// Connection-level commands shared by the sidebar menu, the command palette
// and the home dashboard, so each surface offers the same permission-aware set.
export function useConnectionCommands() {
  const router = useRouter();
  const conns = useConnectionsStore();
  const auth = useAuthStore();
  const ws = useWorkspaceStore();
  const sessions = useConnectionSessionsStore();
  const dialogs = useConnectionDialogsStore();
  const notify = useNotify();
  const { confirmDanger } = useConfirmAction();
  const confirmDisconnect = useDisconnectConfirm();

  function open(id: string): void {
    ws.open(id);
    void router.push({ name: "connection", params: { id } });
  }

  async function toggleFavorite(c: ConnectionSummary): Promise<void> {
    try {
      await conns.setFavorite(c.id, !c.favorite);
    } catch (e) {
      notify.error("Could not update favourites", (e as Error).message);
    }
  }

  async function duplicate(c: ConnectionSummary): Promise<void> {
    try {
      const copy = await conns.duplicateConnection(c.id);
      notify.success("Connection duplicated", copy.name);
      open(copy.id);
      dialogs.openEdit(copy.id);
    } catch (e) {
      notify.error("Could not duplicate connection", (e as Error).message);
    }
  }

  function remove(c: ConnectionSummary): void {
    confirmDanger({
      header: "Delete connection",
      message: `Delete “${c.name}”? This cannot be undone.`,
      accept: async () => {
        try {
          await sessions.deleteConnection(c.id, () =>
            connectionsApi.remove(c.id),
          );
          clearGraphPositions(c.id);
          await conns.refresh();
          notify.success("Connection deleted", c.name);
          if (router.currentRoute.value.params.id === c.id) {
            await router.push({ name: "home" });
          }
        } catch (e) {
          const msg = e instanceof ApiError ? e.message : (e as Error).message;
          notify.error("Could not delete", msg);
        }
      },
    });
  }

  async function disconnect(id: string): Promise<void> {
    await confirmDisconnect(id, async () => {
      try {
        await sessions.disconnect(id);
      } catch (e) {
        notify.error("Could not close session", (e as Error).message);
      }
    });
  }

  async function moveTo(c: ConnectionSummary, folderId?: string) {
    try {
      await conns.moveToFolder(c.id, folderId);
      const folder = conns.folders.find((f) => f.id === folderId);
      notify.success(
        "Connection moved",
        `${c.name} → ${folder?.name ?? "main list"}`,
      );
    } catch (e) {
      notify.error("Could not move the connection", (e as Error).message);
    }
  }

  function moveItems(c: ConnectionSummary): MenuItem | null {
    const current = c.folderId || undefined;
    const targets: MenuItem[] = conns.folders
      .filter((f) => f.id !== current)
      .map((f) => ({
        label: f.name,
        icon: "folder",
        command: () => void moveTo(c, f.id),
      }));
    if (current) {
      targets.unshift({
        label: "Main list",
        icon: "list",
        command: () => void moveTo(c, undefined),
      });
    }
    return targets.length
      ? { label: "Move to folder", icon: "folder-input", items: targets }
      : null;
  }

  function menuItems(c: ConnectionSummary): MenuItem[] {
    const live = ws.isConnected(c.id);
    const entries: (MenuItem | null)[] = [
      { label: "Open", icon: "external-link", command: () => open(c.id) },
      live
        ? {
            label: "Disconnect",
            icon: "unplug",
            command: () => void disconnect(c.id),
          }
        : null,
      {
        label: c.favorite ? "Remove from favourites" : "Add to favourites",
        icon: c.favorite ? "star-off" : "star",
        command: () => void toggleFavorite(c),
      },
      moveItems(c),
      { separator: true },
      c.canManage
        ? {
            label: "Edit…",
            icon: "pencil",
            command: () => dialogs.openEdit(c.id),
          }
        : null,
      c.owned && auth.canCreate
        ? {
            label: "Duplicate",
            icon: "copy",
            command: () => void duplicate(c),
          }
        : null,
      c.canManage ? { separator: true } : null,
      c.canManage
        ? {
            label: "Delete…",
            icon: "trash",
            class: "text-rose-600 dark:text-rose-400",
            command: () => remove(c),
          }
        : null,
    ];
    const items = entries.filter((item): item is MenuItem => item !== null);
    while (items.at(-1)?.separator) items.pop();
    return items;
  }

  return {
    open,
    toggleFavorite,
    duplicate,
    remove,
    disconnect,
    moveTo,
    menuItems,
  };
}
