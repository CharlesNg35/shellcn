import { computed } from "vue";
import { useLocalStorage } from "@vueuse/core";
import {
  TableControlType,
  type DataSource,
  type TableControl,
} from "@/types/projection";

type Remembered = Record<string, Record<string, string>>;

export function isToggle(ctrl: TableControl): boolean {
  return (ctrl.type ?? TableControlType.Toggle) === TableControlType.Toggle;
}

export function offers(ctrl: TableControl, v: string): boolean {
  if (v === "") return true;
  if (isToggle(ctrl)) return v === ctrl.on;
  return (ctrl.options ?? []).some((o) => o.value === v);
}

// The params the controls add to the source: a value of "" (a toggle that is
// off, a select on its "all" option) leaves the param out.
export function controlParams(
  controls: readonly TableControl[],
  value: (ctrl: TableControl) => string,
): Record<string, string> {
  const out: Record<string, string> = {};
  for (const ctrl of controls) {
    const v = value(ctrl);
    if (v !== "") out[ctrl.param] = v;
  }
  return out;
}

export function withParams(
  source: DataSource | undefined,
  params: Record<string, string>,
): DataSource | undefined {
  if (!source || !Object.keys(params).length) return source;
  return { ...source, params: { ...source.params, ...params } };
}

// Each table remembers its controls under `key` (its route and base params),
// so "Active only" stays as the user left it across tabs and connections.
export function useTableControls(
  controls: () => readonly TableControl[],
  key: () => string,
) {
  const remembered = useLocalStorage<Remembered>(
    "shellcn:table-controls",
    {},
    { flush: "sync" },
  );

  // A remembered value the control no longer offers (its plugin changed `on`
  // or its options) falls back to the default rather than failing the read.
  function value(ctrl: TableControl): string {
    const kept = remembered.value[key()]?.[ctrl.param];
    if (kept !== undefined && offers(ctrl, kept)) return kept;
    return ctrl.default ?? "";
  }

  function set(ctrl: TableControl, next: string): void {
    const k = key();
    remembered.value = {
      ...remembered.value,
      [k]: { ...remembered.value[k], [ctrl.param]: next },
    };
  }

  function setToggle(ctrl: TableControl, on: boolean): void {
    set(ctrl, on ? (ctrl.on ?? "") : "");
  }

  const params = computed(() => controlParams(controls(), value));

  return { value, set, setToggle, params };
}
