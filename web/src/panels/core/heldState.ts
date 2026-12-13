import {
  inject,
  onBeforeUnmount,
  provide,
  reactive,
  watch,
  type InjectionKey,
} from "vue";

type HeldStateRegistry = Set<string>;

const heldStateKey: InjectionKey<HeldStateRegistry> = Symbol("heldState");

// A host of several views (a workbench) asks its views which of them hold
// client state, so it only lets go of the ones that can rebuild.
export function provideHeldState(): { holds: (scope: string) => boolean } {
  const held: HeldStateRegistry = reactive(new Set<string>());
  provide(heldStateKey, held);
  return { holds: (scope) => held.has(scope) };
}

// A view reports, under its close scope, whether it now holds state that a
// remount would lose (a mounted terminal, desktop or editor tab).
export function reportHeldState(
  scope: () => string | undefined,
  holds: () => boolean,
): void {
  const held = inject(heldStateKey, null);
  if (!held) return;
  let reported: string | undefined;
  watch(
    [scope, holds],
    ([key, value]) => {
      if (reported && reported !== key) held.delete(reported);
      reported = key;
      if (!key) return;
      if (value) held.add(key);
      else held.delete(key);
    },
    { immediate: true },
  );
  onBeforeUnmount(() => {
    if (reported) held.delete(reported);
  });
}
