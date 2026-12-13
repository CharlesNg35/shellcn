import { computed, reactive, ref, type Ref } from "vue";
import { useToast } from "primevue/usetoast";
import type { DataSource, Row } from "@/types/projection";
import { cellValueEquals } from "../cellEditing";
import {
  deleteMutation,
  insertMutation,
  updateMutation,
  type RowMutation,
} from "../mutation";

const UNKEYED = "This row has no key, so it cannot be saved.";

export interface StagedEditsOptions {
  rows: Ref<Row[]>;
  rid: (row: Row) => string;
  keyFor: (row: Row) => Record<string, unknown> | null;
  insertValues: (row: Row) => Record<string, unknown>;
  sources: () => {
    insert?: DataSource;
    update?: DataSource;
    delete?: DataSource;
  };
  mutate: (src: DataSource, body: RowMutation, row: Row) => Promise<void>;
  // confirm asks once before a commit that writes through these routes.
  confirm?: (routeIds: string[]) => Promise<boolean>;
  reload: () => Promise<void>;
}

// useStagedEdits buffers cell edits, inserted rows and deletions until the
// user commits or discards them.
export function useStagedEdits(opts: StagedEditsOptions) {
  const toast = useToast();
  const edits = reactive(new Map<string, Map<string, unknown>>());
  const insertedRows = reactive(new Set<string>());
  const deletedRows = reactive(new Set<string>());
  const committing = ref(false);

  const pendingCount = computed(() => {
    const ids = new Set<string>();
    for (const id of edits.keys()) ids.add(id);
    for (const id of insertedRows) ids.add(id);
    for (const id of deletedRows) ids.add(id);
    return ids.size;
  });

  const isInserted = (row: Row) => insertedRows.has(opts.rid(row));
  const isDeleted = (row: Row) => deletedRows.has(opts.rid(row));
  const isEdited = (row: Row, field: string) =>
    edits.get(opts.rid(row))?.has(field) ?? false;

  function clear(): void {
    edits.clear();
    insertedRows.clear();
    deletedRows.clear();
  }

  function stageCellEdit(row: Row, field: string, prev: unknown): void {
    const id = opts.rid(row);
    if (insertedRows.has(id)) return; // new row: value ships with the insert
    if (!edits.has(id)) edits.set(id, new Map());
    const inner = edits.get(id)!;
    if (!inner.has(field)) inner.set(field, prev);
    if (cellValueEquals(row[field], inner.get(field))) {
      inner.delete(field);
      if (inner.size === 0) edits.delete(id);
    }
  }

  function stageInsert(row: Row): void {
    opts.rows.value.unshift(row);
    insertedRows.add(opts.rid(row));
  }

  function toggleDelete(row: Row): void {
    const id = opts.rid(row);
    if (insertedRows.has(id)) {
      opts.rows.value = opts.rows.value.filter((r) => opts.rid(r) !== id);
      insertedRows.delete(id);
      edits.delete(id);
      deletedRows.delete(id);
      return;
    }
    if (deletedRows.has(id)) deletedRows.delete(id);
    else deletedRows.add(id);
  }

  // Each row commits independently: a mid-run failure must leave the rows that
  // did land un-staged, so pressing Commit again never replays a mutation.
  async function commit(): Promise<void> {
    const { insert, update, delete: del } = opts.sources();
    const routeIds = [insert, update, del].flatMap((src) =>
      src ? [src.routeId] : [],
    );
    if (opts.confirm && !(await opts.confirm(routeIds))) return;
    committing.value = true;
    const pending = pendingCount.value;
    const failures: Error[] = [];
    const removedIds = new Set<string>();
    let done = 0;
    try {
      for (const row of opts.rows.value) {
        const id = opts.rid(row);
        if (deletedRows.has(id)) continue;
        let body: RowMutation | undefined;
        let src: DataSource | undefined;
        if (insertedRows.has(id)) {
          src = insert;
          body = insertMutation(opts.insertValues(row));
        } else if (edits.has(id) && update) {
          const key = opts.keyFor(row);
          if (!key) {
            failures.push(new Error(UNKEYED));
            continue;
          }
          const values: Record<string, unknown> = {};
          for (const field of edits.get(id)!.keys()) values[field] = row[field];
          src = update;
          body = updateMutation(key, values);
        }
        if (!src || !body) continue;
        try {
          await opts.mutate(src, body, row);
          insertedRows.delete(id);
          edits.delete(id);
          done += 1;
        } catch (err) {
          failures.push(err as Error);
        }
      }
      for (const row of opts.rows.value) {
        const id = opts.rid(row);
        if (!deletedRows.has(id) || insertedRows.has(id) || !del) continue;
        const key = opts.keyFor(row);
        if (!key) {
          failures.push(new Error(UNKEYED));
          continue;
        }
        try {
          await opts.mutate(del, deleteMutation(key), row);
          deletedRows.delete(id);
          edits.delete(id);
          removedIds.add(id);
          done += 1;
        } catch (err) {
          failures.push(err as Error);
        }
      }
      // Deletes that landed are un-staged, so the grid has to drop them here:
      // the reconciling reload only runs when nothing is left pending.
      if (removedIds.size)
        opts.rows.value = opts.rows.value.filter(
          (r) => !removedIds.has(opts.rid(r)),
        );
      if (!failures.length) clear();
      toast.add({
        severity: failures.length ? "warn" : "success",
        summary: `${done} of ${pending} changes committed`,
        detail: failures[0]?.message,
        life: failures.length ? 6000 : 3000,
      });
    } finally {
      committing.value = false;
      if (!pendingCount.value) await opts.reload();
    }
  }

  function discard(): void {
    for (const row of opts.rows.value) {
      const id = opts.rid(row);
      if (insertedRows.has(id)) continue;
      const inner = edits.get(id);
      if (inner) for (const [field, orig] of inner) row[field] = orig;
    }
    opts.rows.value = opts.rows.value.filter(
      (r) => !insertedRows.has(opts.rid(r)),
    );
    clear();
  }

  return {
    pendingCount,
    committing,
    isInserted,
    isDeleted,
    isEdited,
    clear,
    stageCellEdit,
    stageInsert,
    toggleDelete,
    commit,
    discard,
  };
}
