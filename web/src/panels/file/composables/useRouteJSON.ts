import { onScopeDispose, ref, shallowRef } from "vue";
import { apiFetch } from "@/api/client";

// One GET at a time against a route URL: a newer request aborts the older,
// and leaving the scope aborts what is in flight.
export function useRouteJSON<T>() {
  const data = shallowRef<T | null>(null);
  const loading = ref(false);
  const error = ref<string | null>(null);
  let controller: AbortController | null = null;

  async function load(url: string): Promise<T | null> {
    controller?.abort();
    const current = new AbortController();
    controller = current;
    loading.value = true;
    error.value = null;
    try {
      const res = await apiFetch(url, { signal: current.signal });
      const body = (await res.json()) as T;
      if (controller === current) data.value = body;
      return body;
    } catch (e) {
      if (!current.signal.aborted) error.value = (e as Error).message;
      return null;
    } finally {
      if (controller === current) {
        loading.value = false;
        controller = null;
      }
    }
  }

  function reset(): void {
    controller?.abort();
    controller = null;
    data.value = null;
    error.value = null;
    loading.value = false;
  }

  onScopeDispose(reset);
  return { data, loading, error, load, reset };
}
