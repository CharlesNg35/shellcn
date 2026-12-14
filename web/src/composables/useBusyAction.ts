import { useAsyncState } from "@vueuse/core";
import type { Ref } from "vue";

// useBusyAction runs an async action with a busy flag for its button. The flag
// follows the latest run only, and a failure still reaches the caller.
export function useBusyAction<A extends unknown[]>(
  action: (...args: A) => Promise<unknown>,
): { busy: Readonly<Ref<boolean>>; run: (...args: A) => Promise<void> } {
  // useAsyncState calls the action outside its try, so a synchronous throw
  // would leave the flag set; the async wrapper turns it into a rejection.
  const guarded = async (...args: A) => action(...args);
  const { isLoading, executeImmediate } = useAsyncState(guarded, undefined, {
    immediate: false,
    throwError: true,
    onError: () => {},
  });
  return {
    busy: isLoading,
    run: async (...args: A) => {
      await executeImmediate(...args);
    },
  };
}
