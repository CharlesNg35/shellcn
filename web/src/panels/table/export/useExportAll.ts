import { ref } from "vue";
import { useToast } from "primevue/usetoast";
import type { Row } from "@/types/projection";
import { exportRecords, type ExportFormat } from "../../shared/exportData";
import {
  pageThrough,
  WALK_MAX_ROWS,
  type PageFetch,
} from "../stream/pageThrough";

export const EXPORT_MAX_ROWS = WALK_MAX_ROWS;

export interface ExportAllOptions {
  name: () => string;
  columns: () => string[];
  // Fetches one page of the current view (same filter, sort and scope).
  fetch: PageFetch;
}

// useExportAll exports every row of the current view by paging through the
// list route, up to EXPORT_MAX_ROWS, instead of only the loaded page.
export function useExportAll(opts: ExportAllOptions) {
  const toast = useToast();
  const running = ref(false);
  const fetched = ref(0);
  // Each run owns its controller: cancelling aborts that run's request, and a
  // run started afterwards never resumes or reports for an older one.
  let current: AbortController | null = null;

  async function run(format: ExportFormat): Promise<void> {
    if (running.value) return;
    const ctrl = new AbortController();
    current = ctrl;
    running.value = true;
    fetched.value = 0;
    const out: Row[] = [];
    let capped = false;
    try {
      await pageThrough(
        opts.fetch,
        (page) => {
          out.push(...page.items);
          fetched.value = page.count;
          capped = page.capped;
        },
        ctrl.signal,
        EXPORT_MAX_ROWS,
      );
      if (ctrl.signal.aborted) return;
      exportRecords(opts.name(), opts.columns(), out, format);
      toast.add({
        severity: "success",
        summary: `Exported ${out.length.toLocaleString()} rows`,
        detail: capped
          ? `Stopped at the ${EXPORT_MAX_ROWS.toLocaleString()}-row limit.`
          : undefined,
        life: 4000,
      });
    } catch (e) {
      if (ctrl.signal.aborted) return;
      toast.add({
        severity: "error",
        summary: "Export failed",
        detail: (e as Error).message,
        life: 6000,
      });
    } finally {
      if (current === ctrl) {
        current = null;
        running.value = false;
      }
    }
  }

  function cancel(): void {
    if (!current) return;
    current.abort();
    current = null;
    running.value = false;
    toast.add({ severity: "info", summary: "Export cancelled", life: 3000 });
  }

  return { running, fetched, run, cancel };
}
