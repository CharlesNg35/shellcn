import { runAction } from "@/api/dataSource";
import type { FileEntry } from "@/types/projection";
import type { FileFeedback } from "./useFileFeedback";
import type { FileRoutes } from "./useFileRoutes";

export interface FileMutationsOptions {
  connectionId: () => string;
  routes: FileRoutes;
  feedback: FileFeedback;
  cwd: () => string;
  refresh: () => Promise<void>;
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

  function remove(entry: FileEntry): Promise<boolean> {
    const routeId = routes.remove.value;
    if (!routeId) return Promise.resolve(false);
    return feedback.run(
      "delete",
      () =>
        action(
          routeId,
          { path: entry.path },
          routes.params(entry.path),
          "DELETE",
        ),
      { success: "Deleted.", after: options.refresh },
    );
  }

  function removeMany(paths: string[]): Promise<boolean> {
    const routeId = routes.remove.value;
    if (!routeId || paths.length === 0) return Promise.resolve(false);
    return feedback.run(
      "delete",
      async () => {
        for (const path of paths) {
          await action(routeId, { path }, routes.params(path), "DELETE");
        }
      },
      {
        success:
          paths.length === 1 ? "Deleted." : `Deleted ${paths.length} items.`,
        after: options.refresh,
      },
    );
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

  return { mkdir, rename, remove, removeMany, chmod };
}
