import { computed, nextTick, ref, watch, type Ref } from "vue";
import { FileOperation, type FileEntry } from "@/types/projection";
import { octalMode } from "../fileTypes";
import type { useFileMutations, BulkDeleteFailure } from "./useFileMutations";
import type { useFileRoutes } from "./useFileRoutes";
import type { useFileSelection } from "./useFileSelection";

export interface PropertiesChange {
  mode?: string;
  owner?: string;
  group?: string;
}

// A permissions or ownership change waiting for the typed confirmation:
// either can lock users, services or the connection itself out.
export interface AccessChange extends PropertiesChange {
  paths: string[];
  names: string[];
}

export interface FileActionsOptions {
  routes: ReturnType<typeof useFileRoutes>;
  selection: ReturnType<typeof useFileSelection>;
  mutations: ReturnType<typeof useFileMutations>;
  selected: Ref<FileEntry | null>;
  cwd: () => string;
  select: (entry: FileEntry) => Promise<void>;
  focusList: () => void;
}

// The dialogs a folder's actions open, and what each does when confirmed.
export function useFileActions(options: FileActionsOptions) {
  const { routes, selection, mutations, selected } = options;

  const mkdirOpen = ref(false);
  const renameOpen = ref(false);
  const deleteOpen = ref(false);
  const chmodOpen = ref(false);
  const bulkDeleteOpen = ref(false);
  const operationOpen = ref(false);
  const propertiesOpen = ref(false);
  const fileOperation = ref<FileOperation>(FileOperation.Copy);
  const fileOperationRouteId = ref("");
  const destPath = ref("");
  const operationPaths = ref<string[]>([]);
  // Why the operation dialog opened on its own: the destination already holds
  // an item of the same name.
  const operationConflict = ref("");
  const deleteFailures = ref<BulkDeleteFailure[]>([]);
  const deleteAttempted = ref(0);
  const accessChange = ref<AccessChange | null>(null);
  // The access confirm takes the place of the dialog that asked for it, and
  // cancelling it goes back to that dialog with what was entered.
  let accessFrom: Ref<boolean> | null = null;
  const resuming = ref(false);
  const accessOpen = computed({
    get: () => accessChange.value !== null,
    set: (open: boolean) => {
      if (open) return;
      accessChange.value = null;
      returnFromAccess();
    },
  });

  function askAccess(change: AccessChange, from: Ref<boolean>): void {
    accessChange.value = change;
    accessFrom = from;
    from.value = false;
  }

  function returnFromAccess(): void {
    const from = accessFrom;
    accessFrom = null;
    if (!from) return;
    resuming.value = true;
    from.value = true;
    void nextTick(() => (resuming.value = false));
  }
  const accessPhrase = computed(() => {
    const names = accessChange.value?.names ?? [];
    return names.length === 1 ? (names[0] ?? "") : String(names.length);
  });

  const anyOpen = computed(
    () =>
      mkdirOpen.value ||
      renameOpen.value ||
      deleteOpen.value ||
      chmodOpen.value ||
      bulkDeleteOpen.value ||
      operationOpen.value ||
      propertiesOpen.value ||
      accessOpen.value,
  );

  const chmodInitialMode = computed(() => {
    const modes = new Set(
      selection.entries.value.map((e) => octalMode(e.mode)),
    );
    if (modes.size === 1) {
      const [only] = modes;
      if (only) return only;
    }
    if (modes.size > 1) return "";
    return selection.entries.value.some((e) => e.isDir) ? "0755" : "0644";
  });
  const selectionFolders = computed(
    () => selection.entries.value.filter((e) => e.isDir).length,
  );

  const canRename = computed(
    () => routes.canRename.value && Boolean(selected.value),
  );
  const canDelete = computed(
    () => routes.canBulkDelete.value && Boolean(selected.value),
  );

  async function createFolder(name: string): Promise<void> {
    if (await mutations.mkdir(name)) mkdirOpen.value = false;
  }

  async function renameSelected(name: string): Promise<void> {
    const entry = selected.value;
    if (entry && (await mutations.rename(entry, name)))
      renameOpen.value = false;
  }

  async function deleteSelected(): Promise<void> {
    const entry = selected.value;
    if (entry && (await mutations.remove(entry))) deleteOpen.value = false;
  }

  // F2 and Delete in the list act on the focused row, or on the whole checked
  // selection when that row is part of it. Once the dialog closes, focus goes
  // back to the list (the next row when the focused one was deleted).
  let refocusList = false;
  watch(
    () =>
      renameOpen.value ||
      deleteOpen.value ||
      bulkDeleteOpen.value ||
      propertiesOpen.value ||
      accessOpen.value,
    async (open) => {
      if (open || !refocusList) return;
      refocusList = false;
      await nextTick();
      options.focusList();
    },
  );

  async function selectFirst(entry: FileEntry): Promise<boolean> {
    if (selected.value?.path !== entry.path) await options.select(entry);
    return selected.value?.path === entry.path;
  }

  async function renameFromList(entry: FileEntry): Promise<void> {
    if ((await selectFirst(entry)) && canRename.value) {
      refocusList = true;
      renameOpen.value = true;
    }
  }

  async function deleteFromList(entry: FileEntry): Promise<void> {
    if (
      selection.paths.value.size > 1 &&
      selection.paths.value.has(entry.path) &&
      routes.canBulkDelete.value
    ) {
      refocusList = true;
      bulkDeleteOpen.value = true;
      return;
    }
    if ((await selectFirst(entry)) && canDelete.value) {
      refocusList = true;
      deleteOpen.value = true;
    }
  }

  async function propertiesFromList(entry: FileEntry): Promise<void> {
    if (await selectFirst(entry)) {
      refocusList = true;
      propertiesOpen.value = true;
    }
  }

  async function bulkDelete(): Promise<void> {
    const list = selection.entries.value;
    const result = await mutations.removeMany(list);
    if (!result) return;
    bulkDeleteOpen.value = false;
    deleteAttempted.value = list.length;
    deleteFailures.value = result.failed;
    selection.select(result.failed.map((f) => f.entry.path));
  }

  function applyProperties(change: PropertiesChange): void {
    const entry = selected.value;
    if (!entry || !(change.mode || change.owner || change.group)) return;
    askAccess(
      { ...change, paths: [entry.path], names: [entry.name] },
      propertiesOpen,
    );
  }

  function bulkChmod(mode: string): void {
    const list = selection.entries.value;
    if (!list.length) return;
    askAccess(
      {
        mode,
        paths: list.map((e) => e.path),
        names: list.map((e) => e.name),
      },
      chmodOpen,
    );
  }

  async function confirmAccess(): Promise<void> {
    const change = accessChange.value;
    if (!change) return;
    let ok = true;
    if (change.mode) ok = await mutations.chmod(change.paths, change.mode);
    if (ok && (change.owner || change.group))
      ok = await mutations.chown(
        change.paths,
        change.owner ?? "",
        change.group ?? "",
      );
    if (!ok) return;
    accessFrom = null;
    accessChange.value = null;
  }

  function beginFileOperation(
    kind: FileOperation,
    routeId: string | undefined,
    paths = selection.entries.value.map((e) => e.path),
    destination = options.cwd(),
  ): void {
    if (!routeId) return;
    operationPaths.value = paths;
    operationConflict.value = "";
    destPath.value = destination;
    fileOperation.value = kind;
    fileOperationRouteId.value = routeId;
    operationOpen.value = true;
  }

  // A drop onto a folder moves straight away; a clash opens the operation
  // dialog, which offers to replace.
  async function moveInto(
    paths: string[],
    destination: string,
    kind: "move" | "copy" = "move",
  ): Promise<void> {
    const result = await mutations.transfer(kind, paths, destination);
    if (result.status !== "conflict") return;
    const routeId = kind === "move" ? routes.move.value : routes.copy.value;
    const op = kind === "move" ? FileOperation.Move : FileOperation.Copy;
    beginFileOperation(op, routeId, paths, destination);
    operationConflict.value = result.reason;
  }

  return {
    mkdirOpen,
    renameOpen,
    deleteOpen,
    chmodOpen,
    bulkDeleteOpen,
    operationOpen,
    propertiesOpen,
    fileOperation,
    fileOperationRouteId,
    destPath,
    operationPaths,
    operationConflict,
    deleteFailures,
    deleteAttempted,
    anyOpen,
    chmodInitialMode,
    selectionFolders,
    canRename,
    canDelete,
    createFolder,
    renameSelected,
    deleteSelected,
    renameFromList,
    deleteFromList,
    propertiesFromList,
    bulkDelete,
    bulkChmod,
    applyProperties,
    accessChange,
    resuming,
    accessOpen,
    accessPhrase,
    confirmAccess,
    beginFileOperation,
    moveInto,
  };
}

export type FileActions = ReturnType<typeof useFileActions>;
