import { computed, ref, type ComputedRef, type Ref } from "vue";
import { runFormAction, type ResolveContext } from "@/api/dataSource";
import type { KVPanelConfig } from "@/types/projection";
import { keyParams } from "../kvValue";
import type { KVEntry } from "./types";

export interface KVKeyOpsOptions {
  connectionId: () => string;
  config: ComputedRef<KVPanelConfig | undefined>;
  ctx: ComputedRef<ResolveContext>;
  keyParam: ComputedRef<string>;
  selected: Ref<KVEntry | null>;
  // A route the session refuses outright, with why.
  blocked: (routeId?: string) => string | undefined;
  writable: ComputedRef<boolean>;
  // guard asks for the typed name before a write through a privileged route,
  // throwing when the user declines.
  guard?: (routeId: string) => Promise<void>;
}

export type KVKeyNameMode = "rename" | "duplicate";

// Key-level operations besides editing the value: expiry, rename, duplicate.
export function useKVKeyOps(options: KVKeyOpsOptions) {
  const busy = ref(false);
  const ttlOpen = ref(false);
  const nameOpen = ref(false);
  const nameMode = ref<KVKeyNameMode>("rename");

  const route = (id?: string) =>
    options.writable.value && id && !options.blocked(id) ? id : undefined;
  const expireRoute = computed(() =>
    route(options.config.value?.expireRouteId),
  );
  const renameRoute = computed(() =>
    route(options.config.value?.renameRouteId),
  );
  const copyRoute = computed(() => route(options.config.value?.copyRouteId));

  async function call(
    routeId: string,
    body: Record<string, unknown>,
    method: string,
  ): Promise<{ key?: string; ttl?: number }> {
    const entry = options.selected.value!;
    await options.guard?.(routeId);
    busy.value = true;
    try {
      return (await runFormAction(
        options.connectionId(),
        routeId,
        options.ctx.value,
        body,
        keyParams(options.keyParam.value, entry),
        method,
      )) as { key?: string; ttl?: number };
    } finally {
      busy.value = false;
    }
  }

  function setExpiry(seconds: number) {
    return call(expireRoute.value!, { ttl: seconds }, "PUT");
  }

  function renameTo(name: string) {
    return call(renameRoute.value!, { to: name }, "POST");
  }

  function duplicateTo(name: string) {
    return call(copyRoute.value!, { to: name }, "POST");
  }

  function openName(mode: KVKeyNameMode): void {
    nameMode.value = mode;
    nameOpen.value = true;
  }

  return {
    busy,
    ttlOpen,
    nameOpen,
    nameMode,
    expireRoute,
    renameRoute,
    copyRoute,
    setExpiry,
    renameTo,
    duplicateTo,
    openName,
  };
}
