import { computed, reactive, ref, type ComputedRef } from "vue";
import {
  fetchPage,
  resolveParams,
  type ResolveContext,
} from "@/api/dataSource";
import type { DataSource, Option, StreamControl } from "@/types/projection";

// useQueryContext owns a console's pickers (database, schema, …). Each picker
// sets one stream param; it starts on the value the panel was opened with, or
// on the first option, which the plugin orders so the server default leads.
// A picker whose options refer to another (${control.x}) reloads when that
// one changes.
export function useQueryContext(
  connectionId: string,
  controls: ComputedRef<StreamControl[]>,
  source: DataSource | undefined,
  ctx: ResolveContext,
) {
  const initial = safeResolve(source?.params, ctx);
  const values = reactive<Record<string, string>>({});
  for (const ctrl of controls.value) {
    if (initial[ctrl.param]) values[ctrl.param] = initial[ctrl.param];
  }
  const options = ref<Record<string, Option[]>>({});
  const loading = ref<Record<string, boolean>>({});
  let generation = 0;

  async function loadOne(ctrl: StreamControl, run: number): Promise<void> {
    if (!ctrl.optionsSource) return;
    loading.value = { ...loading.value, [ctrl.param]: true };
    try {
      const page = await fetchPage<Option>(
        connectionId,
        ctrl.optionsSource,
        { ...ctx, controls: { ...values } },
        { limit: 500 },
      );
      if (run !== generation) return;
      options.value = { ...options.value, [ctrl.param]: page.items };
      const current = values[ctrl.param];
      if (
        page.items.length &&
        (current === undefined ||
          !page.items.some((o) => String(o.value) === current))
      ) {
        values[ctrl.param] = initial[ctrl.param] ?? String(page.items[0].value);
      }
    } catch {
      if (run === generation) {
        options.value = { ...options.value, [ctrl.param]: [] };
      }
    } finally {
      if (run === generation) {
        loading.value = { ...loading.value, [ctrl.param]: false };
      }
    }
  }

  // Loads every picker in order, so a dependent one sees its parent's value.
  async function load(from = 0): Promise<void> {
    const run = ++generation;
    for (const ctrl of controls.value.slice(from)) {
      await loadOne(ctrl, run);
      if (run !== generation) return;
    }
  }

  function dependsOn(ctrl: StreamControl, param: string): boolean {
    return Object.values(ctrl.optionsSource?.params ?? {}).some((t) =>
      t.includes(`\${control.${param}}`),
    );
  }

  // select changes one picker and reloads the pickers that follow it.
  async function select(param: string, value: string): Promise<void> {
    values[param] = value;
    const index = controls.value.findIndex((c) => c.param === param);
    const dependents = controls.value
      .slice(index + 1)
      .filter((c) => dependsOn(c, param));
    for (const dep of dependents) {
      delete values[dep.param];
      delete initial[dep.param];
    }
    if (dependents.length) await load(index + 1);
  }

  const hasControls = computed(() => controls.value.length > 0);

  // params is the selection as stream params; unset pickers keep the
  // panel's own value.
  const params = computed<Record<string, string>>(() => {
    const out: Record<string, string> = {};
    for (const ctrl of controls.value) {
      if (values[ctrl.param]) out[ctrl.param] = values[ctrl.param];
    }
    return out;
  });

  return {
    values,
    options: computed(() => options.value),
    loading: computed(() => loading.value),
    hasControls,
    params,
    load,
    select,
  };
}

function safeResolve(
  params: Record<string, string> | undefined,
  ctx: ResolveContext,
): Record<string, string> {
  try {
    return resolveParams(params, ctx);
  } catch {
    return {};
  }
}
