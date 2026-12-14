import { useWorkspaceInvalidationStore } from "@/stores/workspaceInvalidation";

// The OSC number a stream writes when a command changed the connection's
// data; it matches TerminalChangedOSC in the SDK.
export const TERMINAL_CHANGED_OSC = 7788;

// terminalChanged turns a stream's changed frames into a connection
// invalidation, so the connection's other panels (a key tree, a table)
// refresh as they do after an action.
export function terminalChanged(
  connectionId: () => string,
  routeId: () => string,
): (data: string) => boolean {
  const invalidations = useWorkspaceInvalidationStore();
  return () => {
    invalidations.invalidate({
      connectionId: connectionId(),
      routeId: routeId(),
      risk: "write",
      source: "ui",
    });
    return true;
  };
}
