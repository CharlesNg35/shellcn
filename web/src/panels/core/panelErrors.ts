import type { InjectionKey } from "vue";

export const panelRetryKey: InjectionKey<() => void> = Symbol("panelRetry");

const PROD_INFO_PREFIX = "https://vuejs.org/error-reference/#runtime-";

// Vue error sources after which a panel cannot be trusted to keep working:
// setup, render, update, mount hooks and async chunk loading. Errors from event
// handlers or watchers are left to the app handler so one failed click does not
// tear down a live session.
const FATAL_CODES = new Set(["0", "1", "13", "15", "bm", "m"]);
const FATAL_DEV_INFO = new Set([
  "setup function",
  "render function",
  "async component loader",
  "component update",
  "beforeMount hook",
  "mounted hook",
]);

export function isFatalPanelError(info: string): boolean {
  if (info.startsWith(PROD_INFO_PREFIX)) {
    return FATAL_CODES.has(info.slice(PROD_INFO_PREFIX.length));
  }
  return FATAL_DEV_INFO.has(info);
}
