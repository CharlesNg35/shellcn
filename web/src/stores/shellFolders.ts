import { defineStore } from "pinia";
import { reactive } from "vue";
import type { ResourceIdentity } from "@/types/projection";
import { registerConnectionCleanup } from "./connectionCleanup";
import { registerSessionCleanup } from "./session";

// A folder a shell reported: the host it names itself by (lower case, "" when
// the report names none) and the decoded path.
export interface ShellFolder {
  host: string;
  path: string;
}

// isLocalFolder tells a report from the terminal's own machine (ShellCN's hook
// names no host) from one a nested session sent after `ssh db01`, whose path
// is on another machine than the connection's file system.
export function isLocalFolder(folder: ShellFolder): boolean {
  return folder.host === "" || folder.host === "localhost";
}

export function folderKey(
  connectionId: string,
  resource?: ResourceIdentity | null,
): string {
  return `${connectionId}|${resource?.uid ?? ""}`;
}

// useShellFolderStore holds the folder each connection's shell last reported
// (OSC 7), per resource, so any file pane on the same connection and resource
// can follow it.
export const useShellFolderStore = defineStore("shellFolders", () => {
  const folders = reactive(new Map<string, ShellFolder>());

  function report(key: string, folder: ShellFolder): void {
    folders.set(key, folder);
  }

  function forgetConnection(connectionId: string): void {
    const prefix = `${connectionId}|`;
    for (const key of [...folders.keys()])
      if (key.startsWith(prefix)) folders.delete(key);
  }

  function reset(): void {
    folders.clear();
  }

  registerSessionCleanup("shellFolders", reset);
  registerConnectionCleanup(forgetConnection);

  return { folders, report, forgetConnection, reset };
});
