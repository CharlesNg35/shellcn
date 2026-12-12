import { ref } from "vue";
import { useToast } from "primevue/usetoast";

export type FilePanelOperation =
  | "upload"
  | "save"
  | "mkdir"
  | "rename"
  | "delete"
  | "chmod"
  | "move"
  | "copy"
  | "archive"
  | null;

export interface RunOptions {
  success?: string;
  after?: () => Promise<void> | void;
}

// Shared busy state + toast feedback so every file operation reports its
// outcome the same way and only one mutation runs at a time.
export function useFileFeedback() {
  const toast = useToast();
  const mutating = ref(false);
  const operation = ref<FilePanelOperation>(null);

  function notifySuccess(detail: string): void {
    toast.add({ severity: "success", summary: "Files", detail, life: 2200 });
  }

  function notifyError(e: unknown): void {
    toast.add({
      severity: "error",
      summary: "File operation failed",
      detail: (e as Error).message,
      life: 4000,
    });
  }

  async function run(
    op: Exclude<FilePanelOperation, null>,
    fn: () => Promise<unknown>,
    options: RunOptions = {},
  ): Promise<boolean> {
    mutating.value = true;
    operation.value = op;
    try {
      await fn();
      if (options.success) notifySuccess(options.success);
      await options.after?.();
      return true;
    } catch (e) {
      notifyError(e);
      return false;
    } finally {
      mutating.value = false;
      operation.value = null;
    }
  }

  return { toast, mutating, operation, notifySuccess, notifyError, run };
}

export type FileFeedback = ReturnType<typeof useFileFeedback>;
