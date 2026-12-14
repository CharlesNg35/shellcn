import { ref, watch, type Ref } from "vue";
import { useToast } from "primevue/usetoast";
import { fetchDoc, type ResolveContext } from "@/api/dataSource";
import type { Column, Row } from "@/types/projection";
import { cellJson } from "@/lib/jsonCell";

// REDACTED_VALUE is the mask the gateway puts in place of a secret.
export const REDACTED_VALUE = "********";

export interface CellRevealOptions {
  connectionId: () => string;
  context: () => ResolveContext;
  rid: (row: Row) => string;
  rows: Ref<Row[]>;
}

function shown(value: unknown): string {
  if (value === null || value === undefined) return "";
  return typeof value === "string" ? value : cellJson(value);
}

// useCellReveal shows a redacted cell through its column's audited reveal
// route. Revealed values live only in memory and are dropped whenever the rows
// reload, so a refresh always hides them again.
export function useCellReveal(opts: CellRevealOptions) {
  const toast = useToast();
  const revealed = ref<Map<string, string>>(new Map());
  const busy = ref<string | null>(null);
  const cellKey = (row: Row, col: Column) => `${opts.rid(row)}\u0000${col.key}`;

  watch(opts.rows, () => {
    if (revealed.value.size) revealed.value = new Map();
  });

  // Only a cell the server actually masked offers Reveal; a column masked by
  // a row condition leaves the other rows in clear.
  function canReveal(row: Row, col: Column): boolean {
    const v = row[col.key];
    return (
      Boolean(col.redacted && col.reveal) &&
      typeof v === "string" &&
      v.includes(REDACTED_VALUE)
    );
  }

  function revealedValue(row: Row, col: Column): string | undefined {
    return revealed.value.get(cellKey(row, col));
  }

  function revealing(row: Row, col: Column): boolean {
    return busy.value === cellKey(row, col);
  }

  async function toggle(row: Row, col: Column): Promise<void> {
    const key = cellKey(row, col);
    if (revealed.value.has(key)) {
      const next = new Map(revealed.value);
      next.delete(key);
      revealed.value = next;
      return;
    }
    if (!col.reveal || busy.value) return;
    busy.value = key;
    try {
      const res = await fetchDoc<{ value?: unknown }>(
        opts.connectionId(),
        { routeId: col.reveal, params: col.revealParams },
        { ...opts.context(), record: row },
      );
      revealed.value = new Map(revealed.value).set(key, shown(res?.value));
    } catch (err) {
      toast.add({
        severity: "error",
        summary: `Could not reveal ${col.label || col.key}`,
        detail: err instanceof Error ? err.message : String(err),
        life: 5000,
      });
    } finally {
      busy.value = null;
    }
  }

  return { canReveal, revealedValue, revealing, toggle };
}

export type CellReveal = ReturnType<typeof useCellReveal>;
