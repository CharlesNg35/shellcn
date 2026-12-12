import { defineStore } from "pinia";
import { registerSessionCleanup } from "@/stores/session";
import { leafNode, type TerminalGridLayoutNode } from "./gridLayout";

export interface TerminalGridState {
  layout: TerminalGridLayoutNode;
  seq: number;
  activePaneId: string;
  splitSizes: Record<string, number[]>;
}

export function freshGridState(): TerminalGridState {
  const layout = leafNode(1);
  return { layout, seq: 1, activePaneId: layout.id, splitSizes: {} };
}

// Grid layouts outlive the panel component, keyed by the terminal's base
// channel key: a remount (KeepAlive eviction, navigating back) restores the
// same panes, which re-attach to their still-open channels instead of leaving
// them orphaned behind a fresh single-pane layout.
export const useTerminalGridStore = defineStore("terminalGrids", () => {
  const grids = new Map<string, TerminalGridState>();

  function get(key: string): TerminalGridState | undefined {
    return grids.get(key);
  }

  function save(key: string, state: TerminalGridState): void {
    grids.set(key, state);
  }

  function forget(key: string): void {
    grids.delete(key);
  }

  function reset(): void {
    grids.clear();
  }

  registerSessionCleanup("terminalGrids", reset);

  return { get, save, forget, reset };
});
