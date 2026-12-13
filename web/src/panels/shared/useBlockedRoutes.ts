import { useConnectionStatusStore } from "@/stores/connectionStatus";

// useBlockedRoutes tells a panel which of its routes the connected session
// refuses outright (a read-only connection's writes), so it can disable those
// controls and say why instead of failing on click.
export function useBlockedRoutes(connectionId: () => string) {
  const status = useConnectionStatusStore();

  function reason(routeId?: string): string | undefined {
    return status.blockedReason(connectionId(), routeId);
  }

  function allowed(routeId?: string): boolean {
    return Boolean(routeId) && !reason(routeId);
  }

  return { reason, allowed };
}
