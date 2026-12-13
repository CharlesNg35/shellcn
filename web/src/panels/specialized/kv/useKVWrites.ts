import { ref, type ComputedRef, type Ref } from "vue";
import { useToast } from "primevue/usetoast";
import { ApiError } from "@/api/client";
import { fetchDoc, runFormAction, type ResolveContext } from "@/api/dataSource";
import { useConfirmAction } from "@/composables/useConfirmAction";
import { formatDurationSeconds } from "@/lib/format";
import type { KVPanelConfig } from "@/types/projection";
import { keyLabel, keyParams, structuredValueError } from "../kvValue";
import type { PrivilegedSave } from "../../shared/usePrivilegedSave";
import type { KVDetail, KVEntry, KVNewKey } from "./types";
import type { useKVKeyOps } from "./useKVKeyOps";
import type { useKVKeys } from "./useKVKeys";
import type { useKVValue } from "./useKVValue";

export interface KVWritesOptions {
  connectionId: () => string;
  config: ComputedRef<KVPanelConfig | undefined>;
  keyParam: ComputedRef<string>;
  ctx: ComputedRef<ResolveContext>;
  selected: Ref<KVEntry | null>;
  keys: ReturnType<typeof useKVKeys>;
  value: ReturnType<typeof useKVValue>;
  keyOps: ReturnType<typeof useKVKeyOps>;
  loadDetail: (entry: KVEntry) => Promise<void>;
  activate: (entry: KVEntry | null) => void;
  notifyError: (summary: string, e: unknown) => void;
  afterCreate: () => void;
  // privileged asks for the typed name before a write through a privileged
  // route; a privileged delete asks it instead of the plain delete dialog.
  privileged: Pick<PrivilegedSave, "confirm" | "privileged">;
}

// Every change a key panel sends: saving a value, creating, deleting,
// renaming, duplicating and setting an expiry.
export function useKVWrites(o: KVWritesOptions) {
  const toast = useToast();
  const { confirmDanger } = useConfirmAction();
  const { config, keyParam, selected, keys, value, keyOps } = o;
  const saving = ref(false);
  // A save carries the value as it was loaded, so the server refuses it when
  // someone else changed the key in the meantime; the user then picks whose
  // version wins.
  const conflictOpen = ref(false);

  function done(summary: string): void {
    toast.add({ severity: "success", summary, life: 2200 });
  }

  async function save(force = false): Promise<void> {
    const entry = selected.value;
    const loaded = value.detail.value;
    const routeId = config.value?.writeRouteId;
    if (!entry || !value.editable.value || !routeId) return;
    value.valueError.value = structuredValueError(
      value.type.value,
      value.editor.value,
    );
    if (value.valueError.value) return;
    const body: Record<string, unknown> = {
      key: entry.key,
      type: value.type.value,
      value: value.editor.value,
    };
    const originalKey = config.value?.originalKey;
    if (originalKey && loaded)
      body[originalKey] = {
        type: loaded.type ?? entry.type ?? "string",
        value: loaded.value ?? "",
      };
    if (force) body.force = true;
    if (!(await o.privileged.confirm(routeId))) return;
    saving.value = true;
    try {
      await runFormAction(
        o.connectionId(),
        routeId,
        o.ctx.value,
        body,
        keyParams(keyParam.value, entry),
        "PUT",
      );
      conflictOpen.value = false;
      done("Key saved");
      keys.upsert({ ...entry, type: value.type.value });
      await o.loadDetail(keys.find(entry.key) ?? entry);
    } catch (e) {
      if (e instanceof ApiError && e.status === 409 && !force) {
        conflictOpen.value = true;
        return;
      }
      o.notifyError("Save failed", e);
    } finally {
      saving.value = false;
    }
  }

  async function reloadAfterConflict(): Promise<void> {
    conflictOpen.value = false;
    const entry = selected.value;
    if (entry) await o.loadDetail(entry);
  }

  // Changing the expiry leaves the value alone, so an unsaved draft survives.
  async function reloadKeepingEdits(entry: KVEntry): Promise<void> {
    if (!value.dirty.value) {
      await o.loadDetail(entry);
      return;
    }
    const routeId = config.value?.readRouteId;
    if (!routeId) return;
    const fresh = await fetchDoc<KVDetail>(
      o.connectionId(),
      { routeId, params: keyParams(keyParam.value, entry) },
      o.ctx.value,
    ).catch(() => null);
    if (fresh && value.detail.value && selected.value?.key === entry.key)
      value.patch({ ttl: fresh.ttl });
  }

  async function applyExpiry(seconds: number): Promise<void> {
    const entry = selected.value;
    if (!entry) return;
    try {
      await keyOps.setExpiry(seconds);
      keyOps.ttlOpen.value = false;
      done(
        seconds > 0
          ? `Expires in ${formatDurationSeconds(seconds)}`
          : "Expiry removed",
      );
      await reloadKeepingEdits(entry);
    } catch (e) {
      o.notifyError("Could not change the expiry", e);
    }
  }

  async function applyName(name: string): Promise<void> {
    const entry = selected.value;
    if (!entry) return;
    const renaming = keyOps.nameMode.value === "rename";
    try {
      const result = renaming
        ? await keyOps.renameTo(name)
        : await keyOps.duplicateTo(name);
      keyOps.nameOpen.value = false;
      const created: KVEntry = { key: result.key || name, type: entry.type };
      if (renaming) keys.remove(entry.key);
      keys.upsert(created);
      done(renaming ? "Key renamed" : "Key duplicated");
      await o.loadDetail(keys.find(created.key) ?? created);
    } catch (e) {
      o.notifyError(renaming ? "Rename failed" : "Duplicate failed", e);
    }
  }

  async function create(created: KVNewKey): Promise<void> {
    const routeId = config.value?.createRouteId;
    if (!routeId) return;
    const invalid = structuredValueError(created.type, created.value);
    if (invalid) {
      o.notifyError("Create failed", invalid);
      return;
    }
    if (!(await o.privileged.confirm(routeId, "Create"))) return;
    saving.value = true;
    try {
      await runFormAction(
        o.connectionId(),
        routeId,
        o.ctx.value,
        { key: created.key, type: created.type, value: created.value },
        { [keyParam.value]: created.key },
        "PUT",
      );
      done("Key created");
      o.afterCreate();
      const entry: KVEntry = { key: created.key, type: created.type };
      keys.upsert(entry);
      await o.loadDetail(keys.find(created.key) ?? entry);
    } catch (e) {
      o.notifyError("Create failed", e);
    } finally {
      saving.value = false;
    }
  }

  async function remove(entry: KVEntry): Promise<void> {
    const routeId = config.value?.deleteRouteId;
    if (!routeId) return;
    if (!(await o.privileged.confirm(routeId, "Delete"))) return;
    saving.value = true;
    try {
      await runFormAction(
        o.connectionId(),
        routeId,
        o.ctx.value,
        {},
        keyParams(keyParam.value, entry),
        "DELETE",
      );
      done("Key deleted");
      const next = keys.remove(entry.key);
      value.show(null);
      o.activate(null);
      if (next) await o.loadDetail(next);
    } catch (e) {
      o.notifyError("Delete failed", e);
    } finally {
      saving.value = false;
    }
  }

  function confirmRemove(): void {
    const entry = selected.value;
    if (!entry || !config.value?.deleteRouteId) return;
    if (o.privileged.privileged(config.value.deleteRouteId)) {
      void remove(entry);
      return;
    }
    confirmDanger({
      header: "Delete key?",
      message: `Delete "${keyLabel(entry)}"? This cannot be undone.`,
      accept: () => remove(entry),
    });
  }

  return {
    saving,
    conflictOpen,
    save,
    reloadAfterConflict,
    applyExpiry,
    applyName,
    create,
    confirmRemove,
  };
}
