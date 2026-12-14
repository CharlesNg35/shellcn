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

// SaveCancelled is thrown by guard when the user declines the typed name, so
// callers can undo quietly instead of reporting a failure.
export class SaveCancelled extends Error {
  constructor() {
    super("Save cancelled.");
    this.name = "SaveCancelled";
  }
}

export function isSaveCancelled(err: unknown): boolean {
  return err instanceof SaveCancelled;
}

// usePrivilegedSave holds a panel save back behind the typed confirmation a
// privileged action gets, when the projection lists its route as privileged.
// It fails closed: until the connection and its projection are known (ready)
// a save is refused, since whether it needs the typed name is not known yet.
// The host renders PrivilegedSaveDialog from action and view.
// panel is the host panel's props (read lazily, so they stay reactive); label
// names the save in the dialog.
export function usePrivilegedSave(
  panel: {
    readonly connectionId: string;
    readonly resource?: ResourceIdentity | null;
  },
  label: () => string = () => "Save",
) {
  const opts = {
    connectionId: () => panel.connectionId,
    resource: () => panel.resource,
    label,
  };
  const connections = useConnectionsStore();
  const pending = shallowRef<PendingSave | null>(null);

  const projection = computed(() => {
    const conn = connections.byId(opts.connectionId());
    return conn ? connections.projections[conn.protocol] : undefined;
  });
  const routes = computed(() => projection.value?.privilegedRoutes ?? null);
  const ready = computed(() => {
    const conn = connections.byId(opts.connectionId());
    return Boolean(conn && connections.projections[conn.protocol]);
  });

  // A critical route is confirmed by the gateway: the save is sent, held
  // (428), and the app's held-confirmation dialog asks for the gateway's
  // phrase and resends. Asking here too would be a second, client-made phrase.
  function critical(routeId: string): boolean {
    return projection.value?.criticalRoutes?.includes(routeId) ?? false;
  }

  function privileged(routeId: string): boolean {
    return (routes.value?.includes(routeId) ?? false) && !critical(routeId);
  }

  function ask(routeId: string, label: string): Promise<boolean> {
    pending.value?.resolve(false);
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
          button: label,
          countHelp: "",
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

  // confirmAny asks once for a batch that writes through any of routeIds,
  // resolving true when none is privileged. While not ready it resolves false;
  // hosts disable their save controls until ready.
  function confirmAny(
    routeIds: string[],
    label = opts.label(),
  ): Promise<boolean> {
    if (!ready.value) return Promise.resolve(false);
    const routeId = routeIds.find(privileged);
    return routeId ? ask(routeId, label) : Promise.resolve(true);
  }

  function confirm(routeId: string, label?: string): Promise<boolean> {
    return confirmAny([routeId], label);
  }

  // guard throws SaveCancelled when the user declines.
  async function guard(routeId: string, label?: string): Promise<void> {
    if (!(await confirm(routeId, label))) throw new SaveCancelled();
  }

  function settle(confirmed: boolean): void {
    const current = pending.value;
    pending.value = null;
    current?.resolve(confirmed);
  }

  return {
    action: computed(() => pending.value?.action ?? null),
    view: computed(() => pending.value?.view ?? null),
    ready,
    privileged,
    confirm,
    confirmAny,
    guard,
    accept: () => settle(true),
    cancel: () => settle(false),
  };
}

export type PrivilegedSave = ReturnType<typeof usePrivilegedSave>;
