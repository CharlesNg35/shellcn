import { computed, ref, watch, type Ref } from "vue";
import { sortedOrder, type CellSortKey } from "@/lib/compareCells";
import { nextSort } from "@/lib/nextSort";
import { autoColumnWidth } from "../table/columns/columnSizing";
import type { Row } from "@/types/projection";
import { displayCell, type CellKind } from "./resultCells";

export const RESULT_MIN_COLUMN_PX = 56;
const RESULT_MAX_COLUMN_PX = 384;

export interface ResultColumn {
  name: string;
  type?: string;
  kind: CellKind;
}

// useResultColumns holds a result grid's per-column state: widths sized from
// a sample of the rows (never the whole result, so the first paint stays
// cheap) and a client-side, type-aware sort that only reorders row indices.
export function useResultColumns(
  columns: Ref<ResultColumn[]>,
  rows: Ref<readonly (readonly unknown[])[]>,
) {
  const sort = ref<CellSortKey[]>([]);
  const userWidths = ref<Record<number, number>>({});

  watch(columns, () => {
    sort.value = [];
    userWidths.value = {};
  });

  function fit(j: number): number {
    const c = columns.value[j]!;
    const { px } = autoColumnWidth(
      { key: String(j), label: c.name, dataType: c.type, maxWidth: "24rem" },
      rows.value as unknown as Row[],
      (row) => displayCell((row as unknown as unknown[])[j], c.kind),
    );
    return Math.min(RESULT_MAX_COLUMN_PX, px);
  }

  const fitted = computed(() => columns.value.map((_, j) => fit(j)));
  const widths = computed(() =>
    fitted.value.map((px, j) => userWidths.value[j] ?? px),
  );

  function resize(j: number, px: number): void {
    userWidths.value = {
      ...userWidths.value,
      [j]: Math.max(RESULT_MIN_COLUMN_PX, Math.round(px)),
    };
  }

  function autofit(j: number): void {
    const rest = { ...userWidths.value };
    delete rest[j];
    userWidths.value = rest;
  }

  function cycleSort(j: number, multi: boolean): void {
    sort.value = nextSort(
      sort.value,
      (k) => k.index === j,
      (desc) => ({ index: j, desc }),
      multi,
    );
  }

  function sortOf(j: number): "ascending" | "descending" | "none" {
    const k = sort.value.find((s) => s.index === j);
    return !k ? "none" : k.desc ? "descending" : "ascending";
  }

  const order = computed(() => sortedOrder(rows.value, sort.value));

  return { widths, resize, autofit, cycleSort, sortOf, order, sort };
}
