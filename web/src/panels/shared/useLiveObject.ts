import { onScopeDispose, ref, watch as vueWatch, type Ref } from "vue";
import { watch as watchResource, type ResolveContext } from "@/api/dataSource";
import type { DataSource, ResourceEvent } from "@/types/projection";
import {
  useRefreshableSource,
  type RefreshableSource,
} from "./useRefreshableSource";
import { useConnectionInvalidationRefresh } from "./useConnectionInvalidationRefresh";
import { useReportWatchEnded } from "../core/watchEnded";

interface LiveObjectOptions<T> {
  initialValue: () => T;
  // accept gates incoming pushes: false stashes the update instead of applying it
  // (e.g. an editor with unsaved edits).
  accept?: () => boolean;
  // active pauses the subscription when false (e.g. an inactive KeepAlive tab).
  active?: Ref<boolean>;
}

export interface LiveObject<T> extends RefreshableSource<T> {
  externalChanged: Ref<boolean>;
  deleted: Ref<boolean>;
  // Why the live subscription gave up for good, or null while it runs.
  watchEnded: Ref<string | null>;
  applyPending: () => void;
  reconnect: () => void;
}

// useLiveObject is the generic single-resource live primitive: an initial fetch
// plus, when watchSource is set, a StreamResource subscription pushing the current
// object. The payload is whatever the route emits (object for detail, string for
// an editor), so it stays plugin-agnostic.
export function useLiveObject<T>(
  connectionId: string,
  watchSource: DataSource | undefined,
  ctx: ResolveContext,
  loader: () => Promise<T>,
  options: LiveObjectOptions<T>,
): LiveObject<T> {
  const base = useRefreshableSource<T>(loader, {
    initialValue: options.initialValue,
  });
  const externalChanged = ref(false);
  const deleted = ref(false);
  const watchEnded = ref<string | null>(null);
  useReportWatchEnded(() => watchEnded.value);
  let pending: T | null = null;
  const accept = options.accept ?? (() => true);

  function onEvent(ev: ResourceEvent): void {
    if (ev.type === "deleted") {
      deleted.value = true;
      return;
    }
    deleted.value = false;
    const next = ev.resource as T | undefined;
    if (next === undefined || next === null) return;
    if (accept()) {
      base.data.value = next;
      base.loadedOnce.value = true;
      externalChanged.value = false;
      pending = null;
    } else {
      pending = next;
      externalChanged.value = true;
    }
  }

  function applyPending(): void {
    if (pending !== null) {
      base.data.value = pending;
      base.loadedOnce.value = true;
      pending = null;
    }
    externalChanged.value = false;
  }

  let stop: (() => void) | null = null;
  function start(): void {
    if (stop || !watchSource) return;
    watchEnded.value = null;
    stop = watchResource(connectionId, watchSource, ctx, onEvent, {
      onResync: () => {
        if (accept()) void base.load();
      },
      onEnded: (reason) => (watchEnded.value = reason),
    });
  }
  function halt(): void {
    stop?.();
    stop = null;
  }
  function reconnect(): void {
    halt();
    if (accept()) void base.load();
    start();
  }

  if (options.active) {
    vueWatch(options.active, (a) => (a ? start() : halt()), {
      immediate: true,
    });
  } else {
    start();
  }
  onScopeDispose(halt);
  useConnectionInvalidationRefresh({
    connectionId: () => connectionId,
    refresh: base.load,
    active: options.active,
    canRefresh: accept,
  });

  return {
    ...base,
    externalChanged,
    deleted,
    watchEnded,
    applyPending,
    reconnect,
  };
}
