import type { ToastMessageOptions } from "primevue/toast";

export interface ToastAction {
  label: string;
  run: () => void;
}

export type ActionableToast = ToastMessageOptions & { action?: ToastAction };

// withAction adds a follow-up button (such as "Details") to a toast; the
// app's toaster renders it and dismisses the toast when it is used.
export function withAction(
  message: ToastMessageOptions,
  action: ToastAction,
): ActionableToast {
  return { ...message, action };
}
