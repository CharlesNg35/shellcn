import type { OpenView } from "@/stores/workspace";
import { withRowRef } from "@/types/projection";
import type {
  ResourceIdentity,
  ResourceType,
  Row,
  TreeGroup,
} from "@/types/projection";

export function refSubtitle(ref: ResourceIdentity): string {
  const location = [ref.scope, ref.namespace].filter(Boolean).join(" / ");
  return [ref.kind, location].filter(Boolean).join(" · ");
}

export function groupResource(
  group: TreeGroup,
  resources: ResourceType[],
): ResourceType | undefined {
  if (group.resourceKind) {
    return resources.find((r) => r.kind === group.resourceKind);
  }
  return resources.find((r) => r.list.routeId === group.source?.routeId);
}

export function groupView(group: TreeGroup): OpenView {
  return {
    id: "group:" + group.key,
    title: group.label,
    icon: group.icon,
    kind: "list",
    groupKey: group.key,
  };
}

export function listView(
  resource: ResourceType,
  params?: Record<string, string>,
): OpenView {
  const suffix = params
    ? ":" +
      Object.entries(params)
        .map(([k, v]) => `${k}=${v}`)
        .join(",")
    : "";
  return {
    id: "list:" + resource.kind + suffix,
    title: resource.title,
    subtitle: params ? Object.values(params).join(" / ") : undefined,
    kind: "list",
    resourceKind: resource.kind,
    params,
  };
}

export function detailView(ref: ResourceIdentity, data: Row = {}): OpenView {
  return {
    id: "detail:" + ref.uid,
    title: ref.name,
    subtitle: refSubtitle(ref),
    kind: "detail",
    ref,
    row: withRowRef({ ...data }, ref),
  };
}

// The view a tree group opens when it is selected: its resource list, or the
// detail of the resource it stands for (e.g. an Overview node).
export function viewForGroup(
  group: TreeGroup,
  resources: ResourceType[],
): OpenView | undefined {
  if (group.ref && resources.some((r) => r.kind === group.ref!.kind)) {
    return detailView(group.ref);
  }
  return groupResource(group, resources) ? groupView(group) : undefined;
}
