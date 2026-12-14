import { rowRef } from "@/types/projection";
import { fetchPage } from "@/api/dataSource";
import type { ResourceIdentity, ResourceType, Row } from "@/types/projection";

export const DETAIL_REFRESH_LIMIT = 200;

interface OpenedFrom {
  kind: "detail" | "list";
  ref?: ResourceIdentity;
  params?: Record<string, string>;
  listParams?: Record<string, string>;
}

// The list params a newly opened detail refetches its row with: the list it
// was opened from, the tree node's, or, for a detail opened from another
// detail of the same kind in the same place, that detail's own.
export function detailListParams(
  from: OpenedFrom | undefined,
  ref: ResourceIdentity,
  parentParams?: Record<string, string>,
): Record<string, string> | undefined {
  if (from?.kind === "list") return from.params;
  if (parentParams) return parentParams;
  const parent = from?.kind === "detail" ? from.ref : undefined;
  if (
    parent &&
    parent.kind === ref.kind &&
    parent.scope === ref.scope &&
    parent.namespace === ref.namespace
  )
    return from?.listParams;
  return undefined;
}
export const DETAIL_REFRESH_TIMEOUT_MS = 8_000;

function sameResource(row: Row, ref: ResourceIdentity): boolean {
  return (
    rowRef(row)?.uid === ref.uid &&
    (!rowRef(row)?.kind || rowRef(row)?.kind === ref.kind)
  );
}

async function withTimeout<T>(
  work: Promise<T>,
  ms: number,
): Promise<T | undefined> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  try {
    return await Promise.race([
      work,
      new Promise<undefined>((resolve) => {
        timer = setTimeout(() => resolve(undefined), ms);
      }),
    ]);
  } finally {
    clearTimeout(timer);
  }
}

// Resources declare no single-row route, so a restored detail looks its row up
// in the resource list it came from: first narrowed by the free-text filter,
// then the plain first page for plugins that ignore the filter.
export async function refetchDetailRow(
  connectionId: string,
  resource: ResourceType,
  ref: ResourceIdentity,
  listParams?: Record<string, string>,
): Promise<Row | undefined> {
  try {
    return await lookupDetailRow(connectionId, resource, ref, listParams);
  } catch {
    return undefined;
  }
}

// lookupDetailRow is refetchDetailRow that tells a failed lookup (it throws)
// apart from an object the list no longer has (undefined).
export async function lookupDetailRow(
  connectionId: string,
  resource: ResourceType,
  ref: ResourceIdentity,
  listParams?: Record<string, string>,
): Promise<Row | undefined> {
  const source = {
    ...resource.list,
    params: { ...resource.list.params, ...listParams },
  };
  const lookup = async (filter?: Record<string, string>) => {
    const page = await fetchPage<Row>(
      connectionId,
      source,
      { resource: ref },
      { limit: DETAIL_REFRESH_LIMIT, filter },
    );
    return page.items.find((row) => sameResource(row, ref));
  };
  const run = async () => (await lookup({ q: ref.name })) ?? (await lookup());
  return withTimeout(run(), DETAIL_REFRESH_TIMEOUT_MS);
}
