import { computed, ref, watch, type Ref } from "vue";
import { fetchPage } from "@/api/dataSource";
import { countNoun } from "@/lib/plural";
import { formatBytes } from "@/panels/specialized/objectDetailFormat";
import type { Action, ResourceIdentity, Row } from "@/types/projection";

// The preview is what the action will act on; one page is the whole answer
// (list routes cap their page at this size).
const PREVIEW_LIMIT = 500;

export interface PreviewItem {
  label: string;
  detail: string;
  size: string;
}

function text(v: unknown): string {
  return v === undefined || v === null ? "" : String(v);
}

// useActionPreview loads an action's declared preview list while its confirm
// is open and summarises it: "3 volumes, 1.2 GiB will be freed".
export function useActionPreview(
  connectionId: Ref<string>,
  action: Ref<Action | null>,
  context: Ref<{ resource: ResourceIdentity | null; record: Row | null }>,
) {
  const rows = ref<Row[]>([]);
  const loading = ref(false);
  const error = ref<string | null>(null);
  let seq = 0;

  const preview = computed(() => action.value?.preview ?? null);

  watch(
    preview,
    async (pv) => {
      const mine = ++seq;
      rows.value = [];
      error.value = null;
      if (!pv) return;
      loading.value = true;
      try {
        const page = await fetchPage<Row>(
          connectionId.value,
          pv.source,
          { resource: context.value.resource, record: context.value.record },
          { limit: PREVIEW_LIMIT },
        );
        if (mine === seq) rows.value = page.items;
      } catch (e) {
        if (mine === seq)
          error.value = e instanceof Error ? e.message : String(e);
      } finally {
        if (mine === seq) loading.value = false;
      }
    },
    { immediate: true },
  );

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
        sum + (typeof r[field] === "number" ? (r[field] as number) : 0),
      0,
    );
  });

  const summary = computed(() => {
    const a = action.value;
    if (!a?.preview || loading.value || error.value) return "";
    const counted = countNoun(rows.value.length, a.noun);
    return totalBytes.value === null
      ? counted
      : `${counted}, ${formatBytes(totalBytes.value)} will be freed`;
  });

  return {
    active: computed(() => Boolean(preview.value)),
    count: computed(() => rows.value.length),
    items,
    loading,
    error,
    summary,
    emptyText: computed(
      () => preview.value?.emptyText ?? "Nothing would be affected.",
    ),
  };
}
