import { useConnectionsStore } from "@/stores/connections";
import type { PluginProjection } from "@/types/projection";

// seedConnection puts a connection and its plugin projection in the store, as
// the workspace has them before a panel mounts. Save controls stay disabled
// until both are known.
export function seedConnection(
  opts: {
    id?: string;
    name?: string;
    protocol?: string;
    privilegedRoutes?: string[];
    criticalRoutes?: string[];
  } = {},
): void {
  const { id = "c1", name = "prod", protocol = "acme" } = opts;
  const store = useConnectionsStore();
  store.connections = [{ id, name, protocol, transport: "direct" } as never];
  store.projections = {
    [protocol]: {
      privilegedRoutes: opts.privilegedRoutes ?? [],
      criticalRoutes: opts.criticalRoutes ?? [],
    } as PluginProjection,
  };
}
