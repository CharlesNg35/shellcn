import { ref } from "vue";
import { useToast } from "primevue/usetoast";

export type FilePanelOperation =
  | "upload"
  | "save"
  | "mkdir"
  | "rename"
  | "delete"
  | "chmod"
  | "chown"
  | "move"
  | "copy"
  | "archive"
  | null;

export interface RunOptions {
  success?: string;
  after?: () => Promise<void> | void;
  // Errors the caller already reported (e.g. a user cancel) skip the toast.
  quiet?: (e: unknown) => boolean;
}

const ERROR_KIND = /^(conflict|invalid input|too large|not found|forbidden): /;

// The gateway prefixes messages with their error class; the reason after it is
// what a person needs to read.
export function describeFileError(e: unknown): string {
  const message = e instanceof Error ? e.message : String(e);
  return message.replace(ERROR_KIND, "");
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

  function notifyInfo(detail: string): void {
    toast.add({ severity: "info", summary: "Files", detail, life: 3000 });
  }

  function notifyError(e: unknown): void {
    toast.add({
      severity: "error",
      summary: "File operation failed",
      detail: describeFileError(e),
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
      if (!options.quiet?.(e)) notifyError(e);
      return false;
    } finally {
      mutating.value = false;
      operation.value = null;
    }
  }

  return {
    toast,
    mutating,
    operation,
    notifySuccess,
    notifyInfo,
    notifyError,
    run,
  };
}

export type FileFeedback = ReturnType<typeof useFileFeedback>;
