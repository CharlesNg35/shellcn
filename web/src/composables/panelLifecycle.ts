import {
  computed,
  getCurrentInstance,
  inject,
  onActivated,
  onDeactivated,
  onScopeDispose,
  provide,
  readonly,
  ref,
  watch,
  type ComputedRef,
  type InjectionKey,
  type Ref,
} from "vue";

export interface PanelLiveContext {
  title: ComputedRef<string | undefined>;
  pinned: ComputedRef<boolean>;
}

const panelLiveKey: InjectionKey<PanelLiveContext> = Symbol("panelLive");

export function providePanelLive(context: PanelLiveContext): void {
  provide(panelLiveKey, context);
}

export function usePanelLive(): PanelLiveContext {
  return (
    inject(panelLiveKey, null) ?? {
      title: computed(() => undefined),
      pinned: computed(() => false),
    }
  );
}

// True while the calling component is on screen: false once a KeepAlive
// ancestor (tab, dock item, connection workspace) hides it, true again when it
// is shown. Components outside any KeepAlive are always active.
export function usePanelActive(): Readonly<Ref<boolean>> {
  const active = ref(true);
  if (getCurrentInstance()) {
    onActivated(() => {
      active.value = true;
    });
    onDeactivated(() => {
      active.value = false;
    });
  }
  return readonly(active);
}

const nextFrame: (cb: () => void) => number =
  typeof requestAnimationFrame === "function"
    ? (cb) => requestAnimationFrame(cb)
    : (cb) => setTimeout(cb, 16) as unknown as number;

const cancelFrame: (id: number) => void =
  typeof cancelAnimationFrame === "function"
    ? (id) => cancelAnimationFrame(id)
    : (id) => clearTimeout(id);

// Coalesces render work to at most once per animation frame, and defers it
// entirely while the panel is hidden: the latest state is rendered once when
// the panel is shown again.
export function useRenderGate(
  render: () => void,
  active: Readonly<Ref<boolean>> = usePanelActive(),
): { schedule: () => void; flush: () => void } {
  let frame = 0;
  let dirty = false;

  function flush(): void {
    if (frame) cancelFrame(frame);
    frame = 0;
    dirty = false;
    render();
  }

  function schedule(): void {
    dirty = true;
    if (frame || !active.value) return;
    frame = nextFrame(() => {
      frame = 0;
      if (dirty && active.value) flush();
    });
  }

  watch(active, (on) => {
    if (on && dirty) schedule();
  });

  onScopeDispose(() => {
    if (frame) cancelFrame(frame);
    frame = 0;
    dirty = false;
  });

  return { schedule, flush };
}

// A disposal guard for async setup work: anything created after an await must
// check alive() and dispose itself when the component is already gone.
export function useAliveGuard(): { alive: () => boolean } {
  let disposed = false;
  onScopeDispose(() => {
    disposed = true;
  });
  return { alive: () => !disposed };
}
