import { useNotify } from "@/composables/useNotify";

// How many hidden tabs holding client state (terminals, desktops, editors,
// open transactions) a strip keeps before telling the user. They are never
// dropped while their tab is open.
export const MAX_HIDDEN_STATEFUL_TABS = 8;

// One notice when a strip goes over that budget; LiveKeepAlive emits `limit`
// once per crossing.
export function useKeptTabNotices(what: string) {
  const notify = useNotify();
  return {
    onLimit(count: number): void {
      notify.warn(
        `${count} ${what} are holding live sessions in the background`,
        "They stay open until you close them. Close the ones you no longer need to free memory.",
      );
    },
  };
}
