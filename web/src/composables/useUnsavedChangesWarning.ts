import { useEventListener } from "@vueuse/core";

// Asks the browser to confirm leaving the page while isDirty() reports
// unsaved changes.
export function useUnsavedChangesWarning(isDirty: () => boolean): void {
  useEventListener(window, "beforeunload", (event: BeforeUnloadEvent) => {
    if (!isDirty()) return;
    event.preventDefault();
    event.returnValue = "";
  });
}
