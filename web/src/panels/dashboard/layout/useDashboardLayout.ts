import { computed, ref, watch, type MaybeRefOrGetter, toValue } from "vue";
import { useDebounceFn } from "@vueuse/core";
import {
  deletePreference,
  getPreference,
  setPreference,
} from "@/api/preferences";
import { useNotify } from "@/composables/useNotify";
import type { DashboardCell } from "@/types/projection";
import {
  isDefault,
  reconcile,
  resizeItem,
  toStored,
  type LayoutItem,
} from "./dashboardLayout";

const SAVE_DELAY_MS = 600;

// The user's arrangement of one dashboard, kept on the connection. The
// manifest order shows until the saved one arrives, so first paint never
// waits; edits apply at once and are saved together once they settle.
export function useDashboardLayout(
  connectionId: MaybeRefOrGetter<string>,
  key: MaybeRefOrGetter<string>,
  cells: MaybeRefOrGetter<DashboardCell[]>,
) {
  const notify = useNotify();
  const saved = ref<unknown>(null);
  const layout = ref<LayoutItem[]>(reconcile(toValue(cells), null));
  let generation = 0;
  // Set by an edit, cleared once saved or reset, so a save still waiting
  // when the user resets does not bring the old layout back.
  let dirty = false;

  async function load(): Promise<void> {
    const mine = ++generation;
    saved.value = null;
    layout.value = reconcile(toValue(cells), null);
    try {
      const pref = await getPreference(toValue(key), {
        connectionId: toValue(connectionId),
      });
      if (mine !== generation) return;
      saved.value = pref?.value ?? null;
      layout.value = reconcile(toValue(cells), saved.value);
    } catch {
      // Unreadable or no access: the manifest layout stands.
    }
  }

  watch(
    () => [toValue(connectionId), toValue(key)],
    () => void load(),
    { immediate: true },
  );
  watch(
    () => toValue(cells).map((c) => c.key),
    () => {
      layout.value = reconcile(
        toValue(cells),
        saved.value ?? toStored(layout.value),
      );
    },
  );

  const save = useDebounceFn(async (): Promise<void> => {
    if (!dirty) return;
    dirty = false;
    const value = toStored(layout.value);
    try {
      await setPreference(toValue(key), value, {
        connectionId: toValue(connectionId),
      });
      saved.value = value;
    } catch (err) {
      notify.error(
        "Could not save the dashboard layout",
        err instanceof Error ? err.message : undefined,
      );
    }
  }, SAVE_DELAY_MS);

  function apply(next: LayoutItem[]): void {
    if (next === layout.value) return;
    layout.value = next;
    dirty = true;
    void save();
  }

  const customized = computed(() => !isDefault(toValue(cells), layout.value));

  return {
    layout,
    customized,
    resize: (cellKey: string, size: { span?: number; rows?: number | null }) =>
      apply(resizeItem(layout.value, cellKey, size)),
    // Puts the given keys (the cells on screen) in this order; hidden cells
    // keep their places.
    order: (keys: string[]) => {
      const rank = new Map(keys.map((k, i) => [k, i]));
      const placed = layout.value.filter((item) => rank.has(item.key));
      const sorted = [...placed].sort(
        (a, b) => (rank.get(a.key) ?? 0) - (rank.get(b.key) ?? 0),
      );
      let i = 0;
      apply(
        layout.value.map((item) => (rank.has(item.key) ? sorted[i++] : item)),
      );
    },
    async reset(): Promise<void> {
      generation++;
      dirty = false;
      layout.value = reconcile(toValue(cells), null);
      saved.value = null;
      try {
        await deletePreference(toValue(key), {
          connectionId: toValue(connectionId),
        });
      } catch (err) {
        notify.error(
          "Could not reset the dashboard layout",
          err instanceof Error ? err.message : undefined,
        );
      }
    },
  };
}
