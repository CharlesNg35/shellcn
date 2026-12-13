import { defineStore } from "pinia";
import { registerSessionCleanup } from "@/stores/session";
import type { TerminalWorkspace } from "./workspace";

// Terminal workspaces outlive the panel component, keyed by the terminal's base
// channel key: a remount (KeepAlive eviction, navigating back) restores the same
// tabs and panes, which re-attach to their still-open channels instead of
// leaving them orphaned behind a fresh single-pane workspace.
export const useTerminalWorkspaceStore = defineStore(
  "terminalWorkspaces",
  () => {
    const workspaces = new Map<string, TerminalWorkspace>();

    function get(key: string): TerminalWorkspace | undefined {
      return workspaces.get(key);
    }

    function save(key: string, state: TerminalWorkspace): void {
      workspaces.set(key, state);
    }

    function forget(key: string): void {
      workspaces.delete(key);
    }

    function reset(): void {
      workspaces.clear();
    }

    registerSessionCleanup("terminalWorkspaces", reset);

    return { get, save, forget, reset };
  },
);
