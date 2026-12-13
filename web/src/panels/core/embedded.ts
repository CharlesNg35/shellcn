import { inject, provide, type InjectionKey } from "vue";

export const embeddedKey: InjectionKey<boolean> = Symbol("panel-embedded");

// provideEmbedded marks the panels below as living inside a card or dialog
// rather than filling a workspace tab, so they can drop full-page chrome.
export function provideEmbedded(): void {
  provide(embeddedKey, true);
}

export function useEmbedded(): boolean {
  return inject(embeddedKey, false);
}
