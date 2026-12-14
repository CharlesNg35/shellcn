import { onScopeDispose, ref, watch, type Ref, type WatchSource } from "vue";

// True once `busy` has stayed true for `after` ms, so a view can say it is
// still waiting instead of showing a skeleton with no word of explanation.
export function useSlowFlag(
  busy: WatchSource<boolean>,
  after = 2000,
): Readonly<Ref<boolean>> {
  const slow = ref(false);
  let timer: ReturnType<typeof setTimeout> | undefined;
  const stop = () => {
    clearTimeout(timer);
    timer = undefined;
  };
  watch(
    busy,
    (now) => {
      stop();
      slow.value = false;
      if (now) timer = setTimeout(() => (slow.value = true), after);
    },
    { immediate: true },
  );
  onScopeDispose(stop);
  return slow;
}
