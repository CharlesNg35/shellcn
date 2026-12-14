import { useConfirm } from "primevue/useconfirm";

interface ConfirmDangerOptions {
  header: string;
  message: string;
  acceptLabel?: string;
  accept: () => void | Promise<void>;
}

// Standard destructive confirmation: a red accept button + a neutral Cancel,
// routed through PrimeVue's ConfirmationService (the global <ConfirmDialog>).
export function useConfirmAction() {
  let confirm: ReturnType<typeof useConfirm> | null = null;
  try {
    confirm = useConfirm();
  } catch {
    confirm = null;
  }

  function ask(options: ConfirmDangerOptions, danger: boolean): void {
    if (!confirm) {
      if (window.confirm(options.message)) void options.accept();
      return;
    }
    confirm.require({
      header: options.header,
      message: options.message,
      icon: danger ? undefined : "info",
      defaultFocus: "reject",
      rejectProps: { label: "Cancel", severity: "secondary", text: true },
      acceptProps: {
        label: options.acceptLabel ?? (danger ? "Delete" : "Confirm"),
        severity: danger ? "danger" : undefined,
      },
      accept: options.accept,
    });
  }

  function confirmDanger(options: ConfirmDangerOptions): void {
    ask(options, true);
  }

  // A confirmation for a consequential but non-destructive action, with a
  // primary accept button.
  function confirmAction(options: ConfirmDangerOptions): void {
    ask(options, false);
  }

  return { confirmDanger, confirmAction };
}
