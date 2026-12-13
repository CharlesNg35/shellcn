import { computed, shallowRef } from "vue";
import { useConnectionsStore } from "@/stores/connections";
import {
  RiskLevel,
  type Action,
  type ResourceIdentity,
} from "@/types/projection";
import type { ConfirmView } from "./ActionConfirmDialog.vue";

interface PendingSave {
  action: Action;
  view: ConfirmView;
  resolve: (confirmed: boolean) => void;
}

// usePrivilegedSave holds a panel save back behind the typed confirmation a
// privileged action gets, when the projection lists its route as privileged.
// The host renders ActionConfirmDialog from action and view.
export function usePrivilegedSave(opts: {
  connectionId: () => string;
  resource: () => ResourceIdentity | null | undefined;
  label: () => string;
}) {
  const connections = useConnectionsStore();
  const pending = shallowRef<PendingSave | null>(null);

  function privileged(routeId: string): boolean {
    const conn = connections.byId(opts.connectionId());
    if (!conn) return false;
    const routes = connections.projections[conn.protocol]?.privilegedRoutes;
    return routes?.includes(routeId) ?? false;
  }

  function confirm(routeId: string): Promise<boolean> {
    if (!privileged(routeId)) return Promise.resolve(true);
    pending.value?.resolve(false);
    const label = opts.label();
    const name =
      opts.resource()?.name ||
      connections.byId(opts.connectionId())?.name ||
      "";
    return new Promise((resolve) => {
      pending.value = {
        action: {
          id: `save:${routeId}`,
          label,
          routeId,
          risk: RiskLevel.Privileged,
          requiresConfirm: true,
        },
        view: {
          header: name ? `${label} ${name}` : label,
          message: name ? `${label} your changes to ${name}?` : "",
          phrase: name || label,
          targets: [],
          dangerous: true,
          critical: false,
          tone: "danger",
        },
        resolve,
      };
    });
  }

  function settle(confirmed: boolean): void {
    const current = pending.value;
    pending.value = null;
    current?.resolve(confirmed);
  }

  return {
    action: computed(() => pending.value?.action ?? null),
    view: computed(() => pending.value?.view ?? null),
    confirm,
    accept: () => settle(true),
    cancel: () => settle(false),
  };
}

export type PrivilegedSave = ReturnType<typeof usePrivilegedSave>;
