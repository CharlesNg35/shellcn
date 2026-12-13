import { ApiError } from "@/api/client";
import { runAction } from "@/api/dataSource";
import type { FileEntry } from "@/types/projection";
import { describeFileError, type FileFeedback } from "./useFileFeedback";
import type { FileRoutes } from "./useFileRoutes";

export interface BulkDeleteFailure {
  entry: FileEntry;
  message: string;
}

export interface BulkDeleteResult {
  deleted: number;
  failed: BulkDeleteFailure[];
}

export type TransferResult =
  { status: "done" | "failed" } | { status: "conflict"; reason: string };

export interface FileMutationsOptions {
  connectionId: () => string;
  routes: FileRoutes;
  feedback: FileFeedback;
  cwd: () => string;
  refresh: () => Promise<void>;
}

function trimSlashes(path: string): string {
  return path.trim().replace(/\/+$/, "");
}

// An empty or shorthand path resolves to the home folder on the server, and the
// open folder or anything above it would take the view with it.
function deletable(path: string, cwd: string): boolean {
  const target = trimSlashes(path);
  if (target === "" || target === "." || target === "~") return false;
  const current = trimSlashes(cwd);
  return current !== target && !current.startsWith(`${target}/`);
}

export function useFileMutations(options: FileMutationsOptions) {
  const { routes, feedback } = options;

  function action(
    routeId: string,
    body: Record<string, unknown>,
    params: Record<string, string>,
    method?: "POST" | "PUT" | "PATCH" | "DELETE",
  ) {
    return runAction(
      options.connectionId(),
      routeId,
      routes.ctx.value,
      body,
      params,
      method,
    );
  }

  function mkdir(name: string): Promise<boolean> {
    const routeId = routes.mkdir.value;
    if (!routeId || !name) return Promise.resolve(false);
    return feedback.run(
      "mkdir",
      () => action(routeId, { name }, routes.params(options.cwd())),
      { success: "Folder created.", after: options.refresh },
    );
  }

  function rename(entry: FileEntry, name: string): Promise<boolean> {
    const routeId = routes.rename.value;
    if (!routeId || !name || name === entry.name) return Promise.resolve(false);
    return feedback.run(
      "rename",
      () => action(routeId, { name }, routes.params(entry.path), "PATCH"),
      { success: "Renamed.", after: options.refresh },
    );
  }

  // Folders are only ever deleted with their contents after the dialog said
  // so; the backend refuses a non-empty folder without this flag.
  function deleteEntry(routeId: string, entry: FileEntry) {
    if (!deletable(entry.path, options.cwd())) {
      return Promise.reject(
        new Error(
          `Can't delete ${entry.path.trim() || "an unnamed entry"} from here.`,
        ),
      );
    }
    const params = routes.params(entry.path);
    if (entry.isDir) params.recursive = "1";
    return action(routeId, { path: entry.path }, params, "DELETE");
  }

  function remove(entry: FileEntry): Promise<boolean> {
    const routeId = routes.remove.value;
    if (!routeId) return Promise.resolve(false);
    return feedback.run("delete", () => deleteEntry(routeId, entry), {
      success: "Deleted.",
      after: options.refresh,
    });
  }

  // Deletes every entry it can and reports the rest, so one failure neither
  // hides the others nor leaves the listing stale.
  async function removeMany(
    list: FileEntry[],
  ): Promise<BulkDeleteResult | null> {
    const routeId = routes.remove.value;
    if (!routeId || list.length === 0) return null;
    const failed: BulkDeleteFailure[] = [];
    await feedback.run(
      "delete",
      async () => {
        for (const entry of list) {
          try {
            await deleteEntry(routeId, entry);
          } catch (e) {
            failed.push({ entry, message: describeFileError(e) });
          }
        }
      },
      { after: options.refresh },
    );
    const deleted = list.length - failed.length;
    if (failed.length === 0) {
      feedback.notifySuccess(
        deleted === 1 ? "Deleted." : `Deleted ${deleted} items.`,
      );
    }
    return { deleted, failed };
  }

  function chmod(paths: string[], mode: string): Promise<boolean> {
    const routeId = routes.chmod.value;
    if (!routeId || paths.length === 0) return Promise.resolve(false);
    return feedback.run(
      "chmod",
      () => action(routeId, { paths, mode }, routes.baseParams()),
      { success: "Permissions updated.", after: options.refresh },
    );
  }

  function chown(
    paths: string[],
    owner: string,
    group: string,
  ): Promise<boolean> {
    const routeId = routes.chown.value;
    if (!routeId || paths.length === 0 || (!owner && !group))
      return Promise.resolve(false);
    return feedback.run(
      "chown",
      () => action(routeId, { paths, owner, group }, routes.baseParams()),
      { success: "Ownership updated.", after: options.refresh },
    );
  }

  // Moves or copies without asking, as a drag or a pane-to-pane transfer does.
  // A name already taken at the destination is left for the caller to resolve.
  async function transfer(
    kind: "move" | "copy",
    paths: string[],
    destination: string,
  ): Promise<TransferResult> {
    const routeId = kind === "move" ? routes.move.value : routes.copy.value;
    if (!routeId || paths.length === 0) return { status: "failed" };
    let conflict = "";
    const noun = paths.length === 1 ? "item" : `${paths.length} items`;
    const ok = await feedback.run(
      kind,
      () =>
        action(
          routeId,
          { paths, destination, overwrite: false },
          routes.baseParams(),
        ),
      {
        success: `${kind === "move" ? "Moved" : "Copied"} ${noun} to ${destination}.`,
        after: options.refresh,
        quiet: (e) => {
          if (!(e instanceof ApiError && e.status === 409)) return false;
          conflict = describeFileError(e);
          return true;
        },
      },
    );
    if (ok) return { status: "done" };
    return conflict
      ? { status: "conflict", reason: conflict }
      : { status: "failed" };
  }

  return { mkdir, rename, remove, removeMany, chmod, chown, transfer };
}
