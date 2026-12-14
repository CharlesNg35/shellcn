import { ref } from "vue";
import { useToast } from "primevue/usetoast";
import {
  cancelStreamedExport,
  streamedExportStatus,
  type StreamedExportFormat,
  type StreamedExportSpec,
  type StreamedExportStatus,
} from "@/api/dataSource";
import { ApiError } from "@/api/client";

export const EXPORT_MAX_ROWS = 100_000;
export const EXPORT_POLL_MS = 1000;
// A link the browser never opened expires on the server after 60 s; until
// then its status may not be known on the instance that answers.
const UNKNOWN_GRACE_MS = 65_000;

export interface ExportAllOptions {
  name: () => string;
  columns: () => string[];
  connectionId: () => string;
  // Starts the server-side export of the current view (same filter, sort and
  // scope) and returns its id.
  start: (
    spec: StreamedExportSpec,
    onError: (message: string) => void,
  ) => Promise<string>;
}

type Phase = "idle" | "preparing" | "running";

function wait(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    const timer = setTimeout(resolve, ms);
    signal.addEventListener("abort", () => {
      clearTimeout(timer);
      resolve();
    });
  });
}

// useExportAll exports every row of the current view on the server, which
// streams the file straight to the browser's downloads, and follows its
// progress until it ends.
export function useExportAll(opts: ExportAllOptions) {
  const toast = useToast();
  const phase = ref<Phase>("idle");
  const fetched = ref(0);
  const running = ref(false);
  let current: { id: string; ctrl: AbortController } | null = null;

  function settle(ctrl: AbortController): boolean {
    if (ctrl.signal.aborted) return false;
    ctrl.abort();
    if (current?.ctrl === ctrl) current = null;
    phase.value = "idle";
    running.value = false;
    return true;
  }

  function fail(ctrl: AbortController, what: string, message: string): void {
    if (!settle(ctrl)) return;
    toast.add({
      severity: "error",
      summary: `Export of ${what} failed`,
      detail: message,
      life: 6000,
    });
  }

  function report(
    ctrl: AbortController,
    what: string,
    st: StreamedExportStatus,
  ): void {
    if (!settle(ctrl)) return;
    const rows = st.rows.toLocaleString();
    const shifted = st.changed
      ? " Rows changed during the export, so some may be skipped or repeated."
      : "";
    switch (st.outcome) {
      case "complete":
        toast.add({
          severity: shifted ? "warn" : "success",
          summary: `Exported ${rows} rows of ${what}`,
          detail: shifted.trim() || undefined,
          life: shifted ? 8000 : 4000,
        });
        break;
      case "truncated":
        toast.add({
          severity: "warn",
          summary: `Exported the first ${rows} rows of ${what}`,
          detail: `Stopped at the ${st.maxRows.toLocaleString()}-row limit; narrow the view with a filter to export the rest.${shifted}`,
          life: 8000,
        });
        break;
      case "aborted":
        toast.add({
          severity: "info",
          summary: `Export of ${what} stopped`,
          detail: `${rows} rows were written before it stopped.`,
          life: 4000,
        });
        break;
      default:
        toast.add({
          severity: "error",
          summary: `Export of ${what} failed`,
          detail: st.error || `It stopped after ${rows} rows.`,
          life: 8000,
        });
    }
  }

  async function follow(
    id: string,
    ctrl: AbortController,
    what: string,
  ): Promise<void> {
    const since = Date.now();
    while (!ctrl.signal.aborted) {
      await wait(EXPORT_POLL_MS, ctrl.signal);
      if (ctrl.signal.aborted) return;
      try {
        const st = await streamedExportStatus(
          opts.connectionId(),
          id,
          ctrl.signal,
        );
        if (ctrl.signal.aborted) return;
        fetched.value = st.rows;
        phase.value = st.state === "preparing" ? "preparing" : "running";
        if (st.state === "done") return report(ctrl, what, st);
      } catch (e) {
        if (ctrl.signal.aborted) return;
        const unknown = e instanceof ApiError && e.status === 404;
        if (!unknown || Date.now() - since > UNKNOWN_GRACE_MS) {
          return fail(
            ctrl,
            what,
            unknown ? "The export never started." : (e as Error).message,
          );
        }
      }
    }
  }

  async function run(format: StreamedExportFormat): Promise<void> {
    if (running.value) return;
    const ctrl = new AbortController();
    running.value = true;
    phase.value = "preparing";
    fetched.value = 0;
    // The toast and its notification entry name the table and format, since
    // the export can end after the user left the view.
    const what = `${opts.name()} (${format.toUpperCase()})`;
    try {
      const id = await opts.start(
        {
          format,
          columns: opts.columns(),
          name: opts.name(),
          maxRows: EXPORT_MAX_ROWS,
        },
        (message) => fail(ctrl, what, message),
      );
      if (ctrl.signal.aborted) return;
      current = { id, ctrl };
      await follow(id, ctrl, what);
    } catch (e) {
      fail(ctrl, what, (e as Error).message);
    }
  }

  function cancel(): void {
    const run = current;
    if (!run || !settle(run.ctrl)) return;
    void cancelStreamedExport(opts.connectionId(), run.id).catch(() => {});
    toast.add({ severity: "info", summary: "Export cancelled", life: 3000 });
  }

  // Leaving the view keeps following the export, so how it ended still reaches
  // the toast and the notification history.

  return { running, phase, fetched, run, cancel };
}
