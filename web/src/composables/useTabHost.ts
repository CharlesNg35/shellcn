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
}

const hosts = shallowRef<TabHost[]>([]);

function add(host: TabHost): void {
  hosts.value = [...hosts.value.filter((h) => h !== host), host];
}

function remove(host: TabHost): void {
  hosts.value = hosts.value.filter((h) => h !== host);
}

// The tab strip the global shortcuts act on: the most recently shown one.
export function activeTabHost(): TabHost | undefined {
  return hosts.value.at(-1);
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
