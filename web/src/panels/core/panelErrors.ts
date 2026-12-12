import type { InjectionKey } from "vue";

export const panelRetryKey: InjectionKey<() => void> = Symbol("panelRetry");

const PROD_INFO_PREFIX = "https://vuejs.org/error-reference/#runtime-";

// Vue error sources after which a panel cannot be trusted to keep working:
// setup, render, update and mount hooks. Errors from event handlers or watchers
// are left to the app handler so one failed click does not tear down a live
// session.
const FATAL_CODES = new Set(["0", "1", "15", "bm", "m"]);
const FATAL_DEV_INFO = new Set([
  "setup function",
  "render function",
  "component update",
  "beforeMount hook",
  "mounted hook",
]);
const LOAD_CODES = new Set(["13"]);
const LOAD_DEV_INFO = new Set(["async component loader"]);

function matches(info: string, codes: Set<string>, dev: Set<string>): boolean {
  if (info.startsWith(PROD_INFO_PREFIX)) {
    return codes.has(info.slice(PROD_INFO_PREFIX.length));
  }
  return dev.has(info);
}

export function isFatalPanelError(info: string): boolean {
  return matches(info, FATAL_CODES, FATAL_DEV_INFO);
}

// A failed chunk load is already rendered by the lazy panel's errorComponent.
export function isPanelLoadError(info: string): boolean {
  return matches(info, LOAD_CODES, LOAD_DEV_INFO);
}
