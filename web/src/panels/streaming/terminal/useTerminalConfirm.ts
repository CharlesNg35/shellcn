import { computed, shallowRef, watch, type Ref } from "vue";
import type { Action } from "@/types/projection";
import type { ConfirmView } from "../../shared/ActionConfirmDialog.vue";

// The OSC number a stream writes to open or settle a confirmation dialog; it
// matches TerminalConfirmOSC in the SDK.
export const TERMINAL_CONFIRM_OSC = 7787;
// Frames over this size are ignored (TerminalConfirmMaxFrame in the SDK).
const MAX_FRAME = 16 << 10;

export interface TerminalConfirmPrompt {
  id: string;
  title: string;
  message?: string;
  command?: string;
  button?: string;
  phrase?: string;
  danger?: boolean;
}

interface ConfirmFrame extends Partial<TerminalConfirmPrompt> {
  id: string;
  settled?: boolean;
}

function decode(data: string): ConfirmFrame | null {
  if (data.length > MAX_FRAME) return null;
  try {
    const bytes = Uint8Array.from(atob(data), (c) => c.charCodeAt(0));
    const frame = JSON.parse(new TextDecoder().decode(bytes)) as ConfirmFrame;
    return typeof frame?.id === "string" && frame.id ? frame : null;
  } catch {
    return null;
  }
}

// useTerminalConfirm turns a stream's confirmation frames into the shared
// confirm dialog and answers it with a control frame, never with keystrokes,
// so nothing typed or pasted into the terminal can confirm. A settle frame
// closes the dialog, which also keeps a replayed buffer from reopening a
// prompt that was already answered.
export function useTerminalConfirm(
  open: Ref<boolean>,
  send: (payload: Record<string, unknown>) => boolean,
) {
  const prompt = shallowRef<TerminalConfirmPrompt | null>(null);

  function handle(data: string): boolean {
    const frame = decode(data);
    if (!frame) return true;
    if (frame.settled) {
      if (prompt.value?.id === frame.id) prompt.value = null;
    } else if (typeof frame.title === "string") {
      prompt.value = { ...frame, title: frame.title };
    }
    return true;
  }

  function answer(ok: boolean): void {
    const current = prompt.value;
    if (!current) return;
    prompt.value = null;
    send({ type: "confirm", id: current.id, ok, phrase: current.phrase ?? "" });
  }

  // A prompt from a stream that has gone away can no longer be answered.
  watch(open, (isOpen) => {
    if (!isOpen) prompt.value = null;
  });

  const action = computed<Action | null>(() =>
    prompt.value
      ? {
          id: `terminal.confirm.${prompt.value.id}`,
          label: prompt.value.title,
          routeId: "",
          risk: prompt.value.danger ? "destructive" : "write",
          critical: Boolean(prompt.value.phrase),
          requiresConfirm: true,
        }
      : null,
  );
  const view = computed<ConfirmView | null>(() => {
    const p = prompt.value;
    if (!p) return null;
    return {
      header: p.title,
      button: p.button || "Run",
      countHelp: "",
      message: p.message ?? "",
      phrase: p.phrase ?? "",
      targets: p.command ? [p.command] : [],
      dangerous: Boolean(p.danger),
      critical: Boolean(p.phrase),
      tone: p.danger ? "danger" : "warn",
    };
  });

  return { prompt, handle, answer, action, view };
}
