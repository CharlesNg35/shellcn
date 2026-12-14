import {
  onActivated,
  onBeforeUnmount,
  onDeactivated,
  onMounted,
  shallowRef,
} from "vue";

export interface TabHost {
  tabs: () => string[];
  active: () => string | undefined;
  activate: (id: string) => void;
  close: (id: string) => void;
  // The pane's element, so the shortcuts follow focus between split panes.
  el?: () => HTMLElement | null | undefined;
  // Sends a tab to the other pane of a split.
  move?: (id: string) => void;
}

const hosts = shallowRef<TabHost[]>([]);

function add(host: TabHost): void {
  hosts.value = [...hosts.value.filter((h) => h !== host), host];
}

function remove(host: TabHost): void {
  hosts.value = hosts.value.filter((h) => h !== host);
}

function paneOf(host: TabHost): HTMLElement | null {
  const el = host.el?.();
  return el?.isConnected ? el : null;
}

// The tab strip the global shortcuts act on: the pane holding focus, else the
// most recently shown one. A host whose pane is not on the page is skipped.
export function activeTabHost(): TabHost | undefined {
  const shown = hosts.value.filter((h) => !h.el || paneOf(h));
  const focused = document.activeElement;
  const owner =
    focused && [...shown].reverse().find((h) => paneOf(h)?.contains(focused));
  return owner || shown.at(-1);
}

// The panes on screen in reading order.
export function visiblePanes(): HTMLElement[] {
  const panes = hosts.value
    .map(paneOf)
    .filter((el): el is HTMLElement => Boolean(el?.getClientRects().length));
  return [...new Set(panes)].sort((a, b) =>
    a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING ? -1 : 1,
  );
}

// Moves focus to the next pane of a split, wrapping around.
export function focusNextPane(step = 1): boolean {
  const panes = visiblePanes();
  if (panes.length < 2) return false;
  const focused = document.activeElement;
  const at = panes.findIndex((p) => focused && p.contains(focused));
  const next = panes[(at + step + panes.length) % panes.length]!;
  next.focus({ preventScroll: true });
  return true;
}

export function useTabHost(host: TabHost): void {
  onMounted(() => add(host));
  onActivated(() => add(host));
  onDeactivated(() => remove(host));
  onBeforeUnmount(() => remove(host));
}

export function cycleTab(host: TabHost, step: number): void {
  const ids = host.tabs();
  if (!ids.length) return;
  const at = ids.indexOf(host.active() ?? "");
  const next = (at + step + ids.length) % ids.length;
  host.activate(ids[next]!);
}

export function nthTab(host: TabHost, n: number): void {
  const ids = host.tabs();
  const id = n >= 9 ? ids.at(-1) : ids[n - 1];
  if (id) host.activate(id);
}
