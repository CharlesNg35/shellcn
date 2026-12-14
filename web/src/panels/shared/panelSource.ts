import { fetchDoc } from "@/api/dataSource";
import type { PanelProps } from "@/panels/core/types";
import type { DataSource } from "@/types/projection";

type SourceProps = Pick<PanelProps, "connectionId" | "resource" | "record">;

// fetchPanelDoc loads a panel's data source resolved against the panel's own
// resource and selected record. Every panel shows a failed load in place with
// Retry, so the app-wide error toast stays out of it.
export function fetchPanelDoc<T = unknown>(
  props: SourceProps,
  source: DataSource,
): Promise<T> {
  return fetchDoc<T>(
    props.connectionId,
    source,
    { resource: props.resource, record: props.record },
    { inlineErrors: true },
  );
}

// panelSourceKey changes exactly when what a panel loads changes: the
// connection, the resource, the route or its params, or the selected record.
// Watch it (with any panel-specific extras) to reload.
export function panelSourceKey(
  props: SourceProps & Pick<PanelProps, "source">,
): string[] {
  return [
    props.connectionId,
    props.resource?.uid ?? "",
    props.source?.routeId ?? "",
    JSON.stringify(props.source?.params ?? {}),
    JSON.stringify(props.record ?? {}),
  ];
}
