import { ref } from "vue";
import type { Router } from "vue-router";

// Browsers word a failed dynamic import differently; a 404 after a deploy
// swapped the hashed chunks and a dropped network look the same here.
const CHUNK_ERROR =
  /Failed to fetch dynamically imported module|error loading dynamically imported module|Importing a module script failed|Unable to preload CSS|Loading (CSS )?chunk .* failed/i;

const RELOAD_KEY = "shellcn:chunk-reload";
// A reload that fails again within this window is not retried on its own.
const RELOAD_GUARD_MS = 60_000;

export const chunkError = ref<Error | null>(null);
let reloading = false;

export function resetChunkErrors(): void {
  chunkError.value = null;
  reloading = false;
}

export function isChunkLoadError(err: unknown): boolean {
  return err instanceof Error && CHUNK_ERROR.test(err.message);
}

function reloadedRecently(): boolean {
  try {
    const at = Number(sessionStorage.getItem(RELOAD_KEY) ?? 0);
    return Date.now() - at < RELOAD_GUARD_MS;
  } catch {
    return true;
  }
}

// The first failure reloads once, which picks up a new deploy's chunks; a
// second one shows the error with a retry instead of looping.
export function handleChunkError(
  err: unknown,
  reload: () => void = () => window.location.reload(),
): void {
  if (!isChunkLoadError(err) || reloading) return;
  if (!reloadedRecently()) {
    try {
      sessionStorage.setItem(RELOAD_KEY, String(Date.now()));
      reloading = true;
      reload();
      return;
    } catch {
      // Without storage the guard cannot hold, so show the error instead.
    }
  }
  chunkError.value = err as Error;
}

export function retryAfterChunkError(): void {
  try {
    sessionStorage.removeItem(RELOAD_KEY);
  } catch {
    // Storage unavailable: the reload still retries.
  }
  window.location.reload();
}

export function installChunkErrorHandling(router: Router): () => void {
  // A failed preload also fails the import a navigation is waiting on; the
  // router then reloads onto that page, so this one waits a tick to defer.
  const onPreloadError = (e: Event) => {
    const payload = (e as Event & { payload?: unknown }).payload;
    window.setTimeout(() => handleChunkError(payload), 0);
  };
  window.addEventListener("vite:preloadError", onPreloadError);
  // Reload at the page the user was going to, so a second failure there
  // shows the error instead of landing back where the click came from.
  const removeError = router.onError((err, to) =>
    handleChunkError(err, () => window.location.assign(to.fullPath)),
  );
  const removeAfter = router.afterEach((_to, _from, failure) => {
    if (failure || chunkError.value) return;
    try {
      sessionStorage.removeItem(RELOAD_KEY);
    } catch {
      // Nothing to clear.
    }
  });
  return () => {
    window.removeEventListener("vite:preloadError", onPreloadError);
    removeError();
    removeAfter();
  };
}
