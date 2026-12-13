import { defineStore } from "pinia";
import { shallowRef } from "vue";
import type { Action } from "../types/projection";

export interface PaletteActionRequest {
  connectionId: string;
  action: Action;
  nonce: number;
}

// A manifest action chosen in the command palette, handed to the runner that
// executes it through the regular action bar (confirmation, forms, dock).
export const usePaletteActionStore = defineStore("paletteAction", () => {
  const pending = shallowRef<PaletteActionRequest | null>(null);
  let nonce = 0;

  function request(connectionId: string, action: Action): void {
    nonce += 1;
    pending.value = { connectionId, action, nonce };
  }

  function clear(): void {
    pending.value = null;
  }

  return { pending, request, clear };
});
