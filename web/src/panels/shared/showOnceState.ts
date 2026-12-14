import { shallowRef } from "vue";

// Kept apart from showOnce.ts so the app shell loads only this state, not the
// result helpers.

export interface ShownSecret {
  label: string;
  value: string;
}

export interface ShowOnceResult {
  title: string;
  secrets: ShownSecret[];
}

// showOnceResult is the secret an action just created; ShowOnceDialog shows
// it, and closing the dialog drops it for good.
export const showOnceResult = shallowRef<ShowOnceResult | null>(null);

export function closeShowOnce(): void {
  showOnceResult.value = null;
}
