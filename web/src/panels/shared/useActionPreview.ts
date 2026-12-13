import { computed, ref, watch, type Ref } from "vue";
import { fetchPage } from "@/api/dataSource";
import { countNoun } from "@/lib/plural";
import { formatBytes } from "@/lib/format";
import type { Action, ResourceIdentity, Row } from "@/types/projection";

// One confirm lists and posts at most this many ids (the SDK's MaxPreviewIDs);
// when more match, the dialog says so and acts on the listed ones only.
export const PREVIEW_CAP = 1000;
// PREVIEW_IDS_KEY is the body key the confirm posts the listed ids under.
export const PREVIEW_IDS_KEY = "ids";
const PAGE = 500;

export interface PreviewItem {
  label: string;
  detail: string;
  size: string;
}

function text(v: unknown): string {
  return v === undefined || v === null ? "" : String(v);
}

// useActionPreview loads an action's declared preview list while its confirm
// is open, summarises it ("3 volumes, 1.2 GiB will be freed") and keeps the
// listed ids, which are what the confirm posts.
export function useActionPreview(
  connectionId: Ref<string>,
  action: Ref<Action | null>,
  context: Ref<{ resource: ResourceIdentity | null; record: Row | null }>,
) {
  const rows = ref<Row[]>([]);
  const total = ref(0);
  const loading = ref(false);
  const error = ref<string | null>(null);
  let seq = 0;

  const preview = computed(() => action.value?.preview ?? null);

  watch(
    preview,
    async (pv) => {
      const mine = ++seq;
      rows.value = [];
      total.value = 0;
      error.value = null;
      if (!pv) return;
      loading.value = true;
      try {
        const ctx = {
          resource: context.value.resource,
          record: context.value.record,
        };
        const idField = pv.idField ?? "id";
        const seen = new Set<string>();
        const loaded: Row[] = [];
        let cursor: string | undefined;
        let matched = 0;
        do {
          const page = await fetchPage<Row>(
            connectionId.value,
            pv.source,
            ctx,
            {
              limit: Math.min(PAGE, PREVIEW_CAP - loaded.length),
              cursor,
            },
          );
          if (mine !== seq) return;
          // Only unique, addressable rows are listed: the confirm posts what
          // the dialog counts, even if a source repeats a row across pages.
          for (const row of page.items) {
            const id = text(row[idField]);
            if (!id || seen.has(id) || loaded.length >= PREVIEW_CAP) continue;
            seen.add(id);
            loaded.push(row);
          }
          matched = Math.max(page.total ?? 0, loaded.length);
          cursor = page.nextCursor || undefined;
        } while (cursor && loaded.length < PREVIEW_CAP);
        rows.value = loaded;
        total.value = matched;
      } catch (e) {
        if (mine === seq)
          error.value = e instanceof Error ? e.message : String(e);
      } finally {
        if (mine === seq) loading.value = false;
      }
    },
    { immediate: true },
  );

  const ids = computed(() => {
    const field = preview.value?.idField ?? "id";
    return rows.value.map((r) => text(r[field]));
  });

  const items = computed<PreviewItem[]>(() => {
    const pv = preview.value;
    if (!pv) return [];
    return rows.value.map((r) => ({
      label: text(r[pv.labelField ?? "name"]),
      detail: pv.detailField ? text(r[pv.detailField]) : "",
      size:
        pv.sizeField && typeof r[pv.sizeField] === "number"
          ? formatBytes(r[pv.sizeField] as number)
          : "",
    }));
  });

  const totalBytes = computed(() => {
    const field = preview.value?.sizeField;
    if (!field) return null;
    return rows.value.reduce(
      (sum, r) =>
        sum + (typeof r[field] === "number" ? Math.max(0, r[field]) : 0),
      0,
    );
  });

  const capped = computed(() => total.value > rows.value.length);

  const summary = computed(() => {
    const a = action.value;
    if (!a?.preview || loading.value || error.value) return "";
    const freed =
      totalBytes.value === null
        ? ""
        : `, ${formatBytes(totalBytes.value)} will be freed`;
    if (!capped.value) return `${countNoun(rows.value.length, a.noun)}${freed}`;
    return `${countNoun(total.value, a.noun)} match. Only the first ${rows.value.length} are listed and ${a.preview.done ?? "acted on"}${freed}; run it again for the rest.`;
  });

  return {
    active: computed(() => Boolean(preview.value)),
    count: computed(() => ids.value.length),
    total,
    capped,
    ids,
    items,
    loading,
    error,
    summary,
    emptyText: computed(
      () => preview.value?.emptyText ?? "Nothing would be affected.",
    ),
  };
}
