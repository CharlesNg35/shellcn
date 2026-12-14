import { ref } from "vue";
import { useToast } from "primevue/usetoast";
import { API_BASE, ApiError, apiFetch } from "@/api/client";
import { saveBlob } from "@/panels/file/transfers/download";
import type { AuditFilters } from "@/types/projection";

export type AuditExportFormat = "csv" | "json" | "ndjson";

// The app's API error handler already toasts these; another toast would repeat it.
function alreadyReported(status: number): boolean {
  return status === 0 || status === 401 || status === 403 || status >= 500;
}

export function auditExportUrl(
  path: string,
  format: AuditExportFormat,
  filters: AuditFilters,
): string {
  const params = new URLSearchParams({ format });
  for (const [key, value] of Object.entries(filters)) {
    if (value?.trim()) params.set(key, value.trim());
  }
  return `${API_BASE}${path}?${params.toString()}`;
}

export function fileNameFrom(disposition: string | null, fallback: string) {
  const match = disposition?.match(/filename="?([^";]+)"?/i);
  return match?.[1] ?? fallback;
}

// useAuditExport downloads every audit row matching the filters, streamed by
// the server, and says how it went. onDone runs after a download, so the page
// can show the export's own audit row.
export function useAuditExport(path: () => string, onDone?: () => void) {
  const toast = useToast();
  const running = ref(false);

  async function run(
    format: AuditExportFormat,
    filters: AuditFilters,
  ): Promise<void> {
    if (running.value) return;
    running.value = true;
    try {
      const res = await apiFetch(auditExportUrl(path(), format, filters));
      const name = fileNameFrom(
        res.headers.get("Content-Disposition"),
        `audit.${format}`,
      );
      saveBlob(await res.blob(), name);
      const cap = Number(res.headers.get("X-Export-Truncated"));
      if (cap > 0) {
        toast.add({
          severity: "warn",
          summary: `Exported the first ${cap.toLocaleString()} rows`,
          detail: `Narrow the filters for the rest. ${name}`,
          life: 8000,
        });
      } else {
        toast.add({
          severity: "success",
          summary: "Audit exported",
          detail: name,
          life: 4000,
        });
      }
      onDone?.();
    } catch (e) {
      if (e instanceof ApiError && alreadyReported(e.status)) return;
      toast.add({
        severity: "error",
        summary: "Audit export failed",
        detail: (e as Error).message,
        life: 6000,
      });
    } finally {
      running.value = false;
    }
  }

  return { running, run };
}
