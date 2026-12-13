import { shallowRef } from "vue";
import type { HeldRequest } from "@/api/dataSource";

export interface PendingConfirmation {
  held: HeldRequest;
  answer: (phrase: string | null) => void;
}

// pendingConfirmation is the request the gateway is holding for its typed
// confirmation; HeldConfirmationDialog shows it.
export const pendingConfirmation = shallowRef<PendingConfirmation | null>(null);

// askForConfirmation is the app's confirmation handler: one held request at a
// time, answered with the typed phrase or null when the person cancels.
export function askForConfirmation(held: HeldRequest): Promise<string | null> {
  pendingConfirmation.value?.answer(null);
  return new Promise((resolve) => {
    pendingConfirmation.value = {
      held,
      answer: (phrase) => {
        pendingConfirmation.value = null;
        resolve(phrase);
      },
    };
  });
}
