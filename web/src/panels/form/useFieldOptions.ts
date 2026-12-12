import { computed, onUnmounted, ref, watch, type Ref } from "vue";
import { fetchPage } from "@/api/dataSource";
import type { Field, Option, ResourceIdentity, Row } from "@/types/projection";

// A route-sourced option set is bounded to one page; once truncated the control
// stops pretending the list is complete and searches the server instead.
export const OPTION_PAGE_LIMIT = 500;
const SEARCH_DEBOUNCE_MS = 250;
const VIRTUAL_THRESHOLD = 100;
const OPTION_HEIGHT = 32;

// rowOption maps a source row to an option using the manifest-declared value
// and label keys, defaulting to value/name/key and label/name.
export function rowOption(field: Field, row: Row): Option {
  const r = row as Record<string, unknown>;
  const raw = field.optionValue
    ? r[field.optionValue]
    : (r.value ?? r.name ?? r.key);
  const value =
    typeof raw === "number" || typeof raw === "boolean"
      ? raw
      : String(raw ?? "");
  const label = field.optionLabel
    ? r[field.optionLabel]
    : (r.label ?? r.name ?? value);
  return { value, label: String(label ?? value) };
}

interface OptionContext {
  field: Ref<Field>;
  connectionId: Ref<string | undefined>;
  resource: Ref<ResourceIdentity | null | undefined>;
  record: Ref<Row | null | undefined>;
}

export function useFieldOptions(ctx: OptionContext) {
  const fetched = ref<Option[] | null>(null);
  const truncated = ref(false);
  const loading = ref(false);
  const options = computed<Option[]>(
    () => fetched.value ?? ctx.field.value.options ?? [],
  );
  const scroller = computed(() =>
    options.value.length > VIRTUAL_THRESHOLD
      ? { itemSize: OPTION_HEIGHT }
      : undefined,
  );
  let request = 0;
  let searchHandle: ReturnType<typeof setTimeout> | undefined;

  async function load(query = ""): Promise<void> {
    const src = ctx.field.value.optionsSource;
    if (!src || !ctx.connectionId.value) return;
    const current = ++request;
    loading.value = true;
    try {
      const page = await fetchPage<Row>(
        ctx.connectionId.value,
        src,
        {
          resource: ctx.resource.value ?? null,
          record: ctx.record.value ?? null,
        },
        { limit: OPTION_PAGE_LIMIT, filter: query ? { q: query } : undefined },
      );
      if (current !== request) return;
      fetched.value = page.items.map((row) => rowOption(ctx.field.value, row));
      if (!query) truncated.value = Boolean(page.nextCursor);
    } catch {
      if (current === request) fetched.value = [];
    } finally {
      if (current === request) loading.value = false;
    }
  }

  // Only a truncated option set needs the server; a complete one is already
  // loaded and PrimeVue's own filter handles it without a round trip.
  function search(query: string): void {
    if (!truncated.value) return;
    if (searchHandle) clearTimeout(searchHandle);
    searchHandle = setTimeout(
      () => void load(query.trim()),
      SEARCH_DEBOUNCE_MS,
    );
  }

  watch(
    () => [
      ctx.field.value.optionsSource,
      ctx.connectionId.value,
      ctx.resource.value?.uid,
      ctx.record.value,
    ],
    () => {
      truncated.value = false;
      void load();
    },
    { immediate: true },
  );

  onUnmounted(() => {
    if (searchHandle) clearTimeout(searchHandle);
  });

  return { options, truncated, loading, scroller, search };
}
