import { computed, onScopeDispose, ref } from "vue";
import type { Row } from "@/types/projection";
import { pageThrough, type PageFetch } from "./pageThrough";

export type LoadAllPhase =
  "idle" | "loading" | "done" | "stopped" | "capped" | "error";

// useLoadAll shows a whole view instead of one page: it walks every page of
// the list route and appends each to the grid as it arrives, so rows show at
// once and the rest stream in. The grid windows the rows it renders, so the
// cost of a page is its parse and append, not its size on screen.
export function useLoadAll(fetch: PageFetch) {
  const on = ref(false);
  const phase = ref<LoadAllPhase>("idle");
  const loaded = ref(0);
  const total = ref<number | undefined>();
  const error = ref<string | null>(null);
  let current: AbortController | null = null;

  function abort(): void {
    current?.abort();
    current = null;
  }

  // stream reads the view from the top; first is true for the page that
  // replaces whatever the grid showed.
  async function stream(
    onPage: (items: Row[], first: boolean) => void,
  ): Promise<void> {
    abort();
    const ctrl = new AbortController();
    current = ctrl;
    on.value = true;
    phase.value = "loading";
    loaded.value = 0;
    total.value = undefined;
    error.value = null;
    let first = true;
    try {
      await pageThrough(
        fetch,
        (page) => {
          onPage(page.items, first);
          first = false;
          loaded.value = page.count;
          total.value = page.total;
          if (page.last) phase.value = page.capped ? "capped" : "done";
        },
        ctrl.signal,
      );
    } catch (e) {
      if (ctrl.signal.aborted) return;
      phase.value = "error";
      error.value = (e as Error).message;
      if (first) throw e;
    } finally {
      if (current === ctrl) current = null;
    }
  }

  function stop(): void {
    if (!current) return;
    abort();
    phase.value = "stopped";
  }

  function exit(): void {
    abort();
    on.value = false;
    phase.value = "idle";
  }

  onScopeDispose(abort);

  return {
    on,
    phase,
    loaded,
    total,
    error,
    running: computed(() => phase.value === "loading"),
    stream,
    stop,
    exit,
    abort,
  };
}
