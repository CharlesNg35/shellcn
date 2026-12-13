import { shallowRef } from "vue";
import type { HeldRequest } from "@/api/dataSource";

export interface PendingConfirmation {
  held: HeldRequest;
  answer: (phrase: string | null) => void;
}

// pendingConfirmation is the request the gateway is holding for its typed
// confirmation; HeldConfirmationDialog shows it. Requests held at the same
// time wait their turn, each confirmed with its own phrase.
export const pendingConfirmation = shallowRef<PendingConfirmation | null>(null);

const queue: PendingConfirmation[] = [];

function showNext(): void {
  pendingConfirmation.value = queue[0] ?? null;
}

// askForConfirmation is the app's confirmation handler: it resolves with the
// typed phrase, or null when the person cancels.
export function askForConfirmation(held: HeldRequest): Promise<string | null> {
  return new Promise((resolve) => {
    const entry: PendingConfirmation = {
      held,
      answer: (phrase) => {
        queue.splice(queue.indexOf(entry), 1);
        showNext();
        resolve(phrase);
      },
    };
    queue.push(entry);
    if (queue.length === 1) showNext();
  });
}
