// Browsers keep only ~16 live WebGL contexts per page and silently drop the
// oldest beyond that. Terminals stay alive in KeepAlive caches and grid panes, so
// WebGL is granted to the visible ones within a budget; the rest render with the
// DOM renderer, which costs nothing while hidden.
export const WEBGL_CONTEXT_BUDGET = 8;

let active = 0;

export function acquireWebglContext(): boolean {
  if (active >= WEBGL_CONTEXT_BUDGET) return false;
  active += 1;
  return true;
}

export function releaseWebglContext(): void {
  active = Math.max(0, active - 1);
}

export function activeWebglContexts(): number {
  return active;
}
