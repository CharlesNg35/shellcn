import { defineStore } from "pinia";
import { shallowRef } from "vue";
import type { Action } from "../types/projection";

export interface PaletteActionRequest {
  connectionId: string;
  action: Action;
  nonce: number;
}

// A manifest action chosen in the command palette, handed to the connection's
// workspace, which takes it exactly once so a remount never replays it.
export const usePaletteActionStore = defineStore("paletteAction", () => {
  const pending = shallowRef<PaletteActionRequest | null>(null);
  let nonce = 0;

  function request(connectionId: string, action: Action): void {
    nonce += 1;
    pending.value = { connectionId, action, nonce };
  }

  function take(connectionId: string): PaletteActionRequest | null {
    const req = pending.value;
    if (!req || req.connectionId !== connectionId) return null;
    pending.value = null;
    return req;
  }

  return { pending, request, take };
});
