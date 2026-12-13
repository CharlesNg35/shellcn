import { ref } from "vue";
import { useToast } from "primevue/usetoast";
import type { Page, Row } from "@/types/projection";
import { exportRecords, type ExportFormat } from "../../shared/exportData";

export const EXPORT_PAGE_SIZE = 1000;
export const EXPORT_MAX_ROWS = 100_000;

export interface ExportAllOptions {
  name: () => string;
  columns: () => string[];
  // Fetches one page of the current view (same filter, sort and scope).
  fetch: (cursor: string, limit: number) => Promise<Page<Row>>;
}

// useExportAll exports every row of the current view by paging through the
// list route, up to EXPORT_MAX_ROWS, instead of only the loaded page.
export function useExportAll(opts: ExportAllOptions) {
  const toast = useToast();
  const running = ref(false);
  const fetched = ref(0);
  let cancelled = false;

  async function run(format: ExportFormat): Promise<void> {
    if (running.value) return;
    running.value = true;
    cancelled = false;
    fetched.value = 0;
    const out: Row[] = [];
    let cursor = "";
    try {
      for (;;) {
        const page = await opts.fetch(cursor, EXPORT_PAGE_SIZE);
        if (cancelled) return;
        out.push(...page.items);
        fetched.value = out.length;
        const more =
          page.nextCursor ||
          (page.total !== undefined && out.length < page.total
            ? String(out.length)
            : "");
        if (!more || !page.items.length || out.length >= EXPORT_MAX_ROWS) break;
        cursor = more;
      }
      const rows = out.slice(0, EXPORT_MAX_ROWS);
      exportRecords(opts.name(), opts.columns(), rows, format);
      toast.add({
        severity: "success",
        summary: `Exported ${rows.length.toLocaleString()} rows`,
        detail:
          out.length >= EXPORT_MAX_ROWS
            ? `Stopped at the ${EXPORT_MAX_ROWS.toLocaleString()}-row limit.`
            : undefined,
        life: 4000,
      });
    } catch (e) {
      toast.add({
        severity: "error",
        summary: "Export failed",
        detail: (e as Error).message,
        life: 6000,
      });
    } finally {
      running.value = false;
    }
  }

  function cancel(): void {
    if (!running.value) return;
    cancelled = true;
    running.value = false;
    toast.add({ severity: "info", summary: "Export cancelled", life: 3000 });
  }

  return { running, fetched, run, cancel };
}
