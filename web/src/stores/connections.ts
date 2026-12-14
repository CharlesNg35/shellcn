import { defineStore } from "pinia";
import { ref } from "vue";
import { connectionsApi, connectionFoldersApi } from "../api/connections";
import { pluginsApi } from "../api/plugins";
import { registerSessionCleanup } from "./session";
import { createCatalogChannel, type CatalogShare } from "./catalogChannel";
import { useAuthStore } from "./auth";
import type { ConnectionCreate, ConnectionUpdate } from "../api/connections";
import type {
  ConnectionDetail,
  ConnectionFolder,
  ConnectionSummary,
  PluginProjection,
  PluginSummary,
} from "../types/projection";

export const useConnectionsStore = defineStore("connections", () => {
  const connections = ref<ConnectionSummary[]>([]);
  const folders = ref<ConnectionFolder[]>([]);
  const plugins = ref<PluginSummary[]>([]);
  const projections = ref<Record<string, PluginProjection>>({});
  const loaded = ref(false);
  let loadInflight: Promise<void> | null = null;

  async function load(): Promise<void> {
    if (loadInflight) return loadInflight;
    loadInflight = (async () => {
      const [, p] = await Promise.all([fetchCatalog(true), pluginsApi.list()]);
      plugins.value = p;
      loaded.value = true;
    })().finally(() => {
      loadInflight = null;
    });
    return loadInflight;
  }

  // Projections are fetched on demand and cached — the catalog is never
  // bulk-loaded. Concurrent callers for the same plugin share one request.
  const projectionInflight = new Map<string, Promise<void>>();
  async function projection(name: string): Promise<PluginProjection> {
    if (projections.value[name]) return projections.value[name];
    let pending = projectionInflight.get(name);
    if (!pending) {
      pending = pluginsApi
        .get(name)
        .then((fetched) => {
          projections.value = { ...projections.value, [name]: fetched };
        })
        .finally(() => projectionInflight.delete(name));
      projectionInflight.set(name, pending);
    }
    await pending;
    return projections.value[name];
  }

  function byId(id: string): ConnectionSummary | undefined {
    return connections.value.find((c) => c.id === id);
  }

  function pluginTitle(protocol: string): string {
    return plugins.value.find((p) => p.name === protocol)?.title ?? protocol;
  }

  // The ETags of the lists we hold, so a revalidation costs a 304 when nothing
  // changed. Agent reachability is not covered by them.
  const etags = { connections: "", folders: "" };

  function apply(share: CatalogShare): void {
    if (share.connections) {
      connections.value = share.connections.body;
      etags.connections = share.connections.etag;
    }
    if (share.folders) {
      folders.value = share.folders.body;
      etags.folders = share.folders.etag;
    }
  }

  // A sibling tab's read, minus the lists this tab already holds.
  const auth = useAuthStore();
  const currentUser = () => auth.user?.id ?? "";

  const channel = createCatalogChannel((share) => {
    if (!loaded.value || !share.userId || share.userId !== currentUser()) {
      return;
    }
    apply({
      userId: share.userId,
      full: share.full,
      connections:
        share.connections?.etag !== etags.connections
          ? share.connections
          : undefined,
      folders:
        share.folders?.etag !== etags.folders ? share.folders : undefined,
    });
  });

  async function fetchCatalog(force: boolean): Promise<void> {
    const userId = currentUser();
    const [c, f] = await Promise.all([
      connectionsApi.listIfChanged(force ? "" : etags.connections),
      connectionFoldersApi.listIfChanged(force ? "" : etags.folders),
    ]);
    // A read still in flight across a sign-out belongs to nobody now.
    if (userId !== currentUser()) return;
    const share: CatalogShare = { userId, full: force };
    if (c.changed) share.connections = { etag: c.etag, body: c.body };
    if (f.changed) share.folders = { etag: f.etag, body: f.body };
    apply(share);
    channel.publish(share);
  }

  // refresh re-reads the catalog unconditionally: after a mutation, and to
  // pick up agent reachability, which no catalog version covers.
  function refresh(): Promise<void> {
    return fetchCatalog(true);
  }

  // revalidate re-reads only the lists that changed since we last read them.
  function revalidate(): Promise<void> {
    return fetchCatalog(false);
  }

  async function refreshPlugins(): Promise<void> {
    plugins.value = await pluginsApi.list();
    projections.value = {};
  }

  async function createFolder(input: {
    name: string;
    color: ConnectionFolder["color"];
    parentId?: string;
  }): Promise<ConnectionFolder> {
    const folder = await connectionFoldersApi.create(input);
    folders.value = [...folders.value, folder].sort(
      (a, b) => a.sortOrder - b.sortOrder || a.name.localeCompare(b.name),
    );
    return folder;
  }

  async function updateFolder(
    id: string,
    input: { name: string; color: ConnectionFolder["color"] },
  ): Promise<ConnectionFolder> {
    const folder = await connectionFoldersApi.update(id, input);
    const merged = mergeFolder(
      folder,
      folders.value.find((f) => f.id === id),
    );
    folders.value = folders.value.map((f) => (f.id === id ? merged : f));
    return merged;
  }

  async function createConnection(
    input: ConnectionCreate,
  ): Promise<ConnectionSummary> {
    const created = await connectionsApi.create(input);
    connections.value = [...connections.value, created].sort(
      (a, b) => connectionSortOrder(a) - connectionSortOrder(b),
    );
    return created;
  }

  async function updateConnection(
    id: string,
    input: ConnectionUpdate,
  ): Promise<ConnectionDetail> {
    const updated = await connectionsApi.update(id, input);
    const existing = connections.value.find((c) => c.id === id);
    connections.value = connections.value.map((c) =>
      c.id === id ? mergeConnectionSummary(c, updated, input) : c,
    );
    if (!existing) await refresh();
    return updated;
  }

  async function setFavorite(id: string, favorite: boolean): Promise<void> {
    const apply = (value: boolean) => {
      connections.value = connections.value.map((c) =>
        c.id === id ? { ...c, favorite: value } : c,
      );
    };
    apply(favorite);
    try {
      const res = await connectionsApi.setFavorite(id, favorite);
      apply(res.favorite);
    } catch (e) {
      apply(!favorite);
      throw e;
    }
  }

  async function duplicateConnection(id: string): Promise<ConnectionSummary> {
    const created = await connectionsApi.duplicate(id);
    await refresh();
    return byId(created.id) ?? created;
  }

  // Puts a connection at the end of a folder (or of the main list), the
  // keyboard and menu counterpart of dragging it there.
  async function moveToFolder(id: string, folderId?: string): Promise<void> {
    const sortOrder =
      Math.max(
        -1,
        ...connections.value
          .filter((c) => c.id !== id && (c.folderId || undefined) === folderId)
          .map((c) => c.sortOrder ?? 0),
      ) + 1;
    await saveLayout([{ connectionId: id, folderId, sortOrder }]);
  }

  async function deleteFolder(id: string): Promise<void> {
    const deleted = folders.value.find((f) => f.id === id);
    const targetParentId = deleted?.parentId;
    await connectionFoldersApi.remove(id);
    folders.value = folders.value.filter((f) => f.id !== id);
    folders.value = folders.value.map((f) =>
      f.parentId === id ? { ...f, parentId: targetParentId } : f,
    );
    connections.value = connections.value.map((c) =>
      c.folderId === id ? { ...c, folderId: targetParentId } : c,
    );
  }

  async function saveLayout(
    items: Array<{
      connectionId: string;
      folderId?: string;
      sortOrder: number;
    }>,
    folderItems: Array<{
      folderId: string;
      parentId?: string;
      sortOrder: number;
    }> = [],
  ): Promise<void> {
    await connectionsApi.saveLayout(items, folderItems);
    const byId = new Map(items.map((i) => [i.connectionId, i]));
    connections.value = connections.value.map((c) => {
      const item = byId.get(c.id);
      return item
        ? {
            ...c,
            folderId: item.folderId || undefined,
            sortOrder: item.sortOrder,
          }
        : c;
    });
    const folderById = new Map(folderItems.map((f) => [f.folderId, f]));
    folders.value = folders.value
      .map((folder) => {
        const item = folderById.get(folder.id);
        return item
          ? { ...folder, parentId: item.parentId, sortOrder: item.sortOrder }
          : folder;
      })
      .sort(
        (a, b) => a.sortOrder - b.sortOrder || a.name.localeCompare(b.name),
      );
  }

  function reset(): void {
    etags.connections = "";
    etags.folders = "";
    connections.value = [];
    folders.value = [];
    plugins.value = [];
    projections.value = {};
    loaded.value = false;
  }

  registerSessionCleanup("connections", reset);

  return {
    connections,
    folders,
    plugins,
    projections,
    loaded,
    reset,
    load,
    refresh,
    revalidate,
    sharedWithin: channel.sharedWithin,
    refreshPlugins,
    createConnection,
    updateConnection,
    createFolder,
    updateFolder,
    deleteFolder,
    saveLayout,
    moveToFolder,
    setFavorite,
    duplicateConnection,
    projection,
    byId,
    pluginTitle,
  };
});

function mergeFolder(
  next: ConnectionFolder,
  existing?: ConnectionFolder,
): ConnectionFolder {
  return {
    ...existing,
    ...next,
    name: next.name,
    color: next.color,
    parentId: next.parentId ?? existing?.parentId,
    sortOrder: next.sortOrder ?? existing?.sortOrder ?? 0,
  };
}

function mergeConnectionSummary(
  existing: ConnectionSummary,
  updated: ConnectionDetail,
  input: ConnectionUpdate,
): ConnectionSummary {
  return {
    ...existing,
    name: updated.name || input.name,
    protocol: updated.protocol || existing.protocol,
    transport: updated.transport || input.transport,
    config: updated.config ?? input.config ?? existing.config,
    recording: updated.recording ?? stringRecord(input.recording),
    aiMode: updated.aiMode ?? input.aiMode,
    aiAllowDestructive:
      updated.aiAllowDestructive ?? input.aiAllowDestructive ?? false,
    aiAutoApprove: updated.aiAutoApprove ?? input.aiAutoApprove ?? false,
    environment: (updated.environment ??
      input.environment ??
      existing.environment) as ConnectionSummary["environment"],
  };
}

function connectionSortOrder(a: ConnectionSummary): number {
  return a.sortOrder ?? Number.MAX_SAFE_INTEGER;
}

function stringRecord(
  value: Record<string, unknown> | undefined,
): Record<string, string> | undefined {
  if (!value) return undefined;
  return Object.fromEntries(
    Object.entries(value).filter(
      (entry): entry is [string, string] => typeof entry[1] === "string",
    ),
  );
}
