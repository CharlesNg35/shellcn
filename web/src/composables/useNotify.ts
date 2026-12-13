import { useToast } from "primevue/usetoast";
import { withAction } from "./toastAction";

export function useNotify() {
  const toast = useToast();
  return {
    success(summary: string, detail?: string): void {
      toast.add({ severity: "success", summary, detail, life: 3000 });
    },
    error(summary: string, detail?: string): void {
      toast.add({ severity: "error", summary, detail, life: 5000 });
    },
    warn(summary: string, detail?: string): void {
      toast.add({ severity: "warn", summary, detail, life: 6000 });
    },
    // stale: a save refused because someone else changed the record since it
    // was loaded; the form stays open and Reload brings in the latest.
    stale(summary: string, detail: string, reload: () => void): void {
      toast.add(
        withAction(
          { severity: "error", summary, detail, life: 10000 },
          { label: "Reload", run: reload },
        ),
      );
    },
    info(summary: string, detail?: string): void {
      toast.add({ severity: "info", summary, detail, life: 3000 });
    },
  };
}
