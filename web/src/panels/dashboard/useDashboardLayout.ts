import { computed, ref, shallowRef, watch, type Ref } from "vue";
import { useAuthStore } from "@/stores/auth";
import type { DashboardCell } from "@/types/projection";
import {
  defaultLayout,
  mergeLayout,
  sameLayout,
  type LayoutItem,
} from "./dashboardLayout";

const PREFIX = "shellcn.dashboard.layout";

export function dashboardLayoutStorageKey(
  userId: string,
  dashboardId: string,
): string {
  return `${PREFIX}:${userId}:${dashboardId}`;
}

function read(key: string): unknown {
  try {
    const raw = localStorage.getItem(key);
    return raw ? JSON.parse(raw) : null;
  } catch {
    return null;
  }
}

// A dashboard's arrangement, remembered per user and per dashboard. Without a
// dashboard id or a signed-in user the manifest's layout is used and nothing
// is saved.
export function useDashboardLayout(
  dashboardId: Ref<string | null>,
  cells: Ref<DashboardCell[]>,
) {
  const auth = useAuthStore();
  const storageKey = computed(() =>
    dashboardId.value && auth.user?.id
      ? dashboardLayoutStorageKey(auth.user.id, dashboardId.value)
      : null,
  );
  const layout = shallowRef<LayoutItem[]>([]);
  // Whether the user arranged this dashboard, rather than the manifest.
  const customized = ref(false);

  watch(
    [storageKey, cells],
    ([key, list]) => {
      const saved = key ? read(key) : null;
      layout.value = mergeLayout(saved, list);
      customized.value = Array.isArray(saved) && saved.length > 0;
    },
    { immediate: true },
  );

  function save(next: LayoutItem[]): void {
    if (sameLayout(next, layout.value) && customized.value) return;
    layout.value = next;
    customized.value = true;
    const key = storageKey.value;
    if (!key) return;
    try {
      localStorage.setItem(key, JSON.stringify(next));
    } catch {
      // Storage full or blocked: the arrangement lasts for this visit only.
    }
  }

  function reset(): void {
    layout.value = defaultLayout(cells.value);
    customized.value = false;
    const key = storageKey.value;
    if (key) localStorage.removeItem(key);
  }

  return {
    layout,
    customized,
    persistent: computed(() => storageKey.value !== null),
    save,
    reset,
  };
}
