import { computed, type ComputedRef, type Ref } from "vue";
import type { FileBrowserConfig } from "@/types/projection";
import type { PanelProps } from "../../core/types";

export interface FileRoutes {
  config: ComputedRef<FileBrowserConfig | undefined>;
  pathParam: ComputedRef<string>;
  read: ComputedRef<string | undefined>;
  download: ComputedRef<string | undefined>;
  write: ComputedRef<string | undefined>;
  upload: ComputedRef<string | undefined>;
  mkdir: ComputedRef<string | undefined>;
  rename: ComputedRef<string | undefined>;
  remove: ComputedRef<string | undefined>;
  move: ComputedRef<string | undefined>;
  copy: ComputedRef<string | undefined>;
  chmod: ComputedRef<string | undefined>;
  archive: ComputedRef<string | undefined>;
  writable: ComputedRef<boolean>;
  canUpload: ComputedRef<boolean>;
  canMkdir: ComputedRef<boolean>;
  canBulkDelete: ComputedRef<boolean>;
  canMove: ComputedRef<boolean>;
  canCopy: ComputedRef<boolean>;
  canChmod: ComputedRef<boolean>;
  canArchive: ComputedRef<boolean>;
  selectable: ComputedRef<boolean>;
  ctx: ComputedRef<{
    resource: PanelProps["resource"];
    record: PanelProps["record"];
  }>;
  params: (path: string) => Record<string, string>;
  baseParams: () => Record<string, string>;
}

// Single place that merges source params, control values and the path param,
// so every file operation targets the same scope.
export function useFileRoutes(
  props: PanelProps,
  controlValues: Record<string, string>,
): FileRoutes {
  const config = computed(() => props.config as FileBrowserConfig | undefined);
  const pathParam = computed(() => config.value?.pathParam ?? "path");
  const routes = computed(() => config.value?.routes);
  const writable = computed(() => Boolean(config.value?.writable));
  const route = (key: keyof NonNullable<FileBrowserConfig["routes"]>) =>
    computed(() => routes.value?.[key]);

  const read = route("read");
  const download = route("download");
  const write = route("write");
  const mkdir = route("mkdir");
  const rename = route("rename");
  const remove = route("delete");
  const move = route("move");
  const copy = route("copy");
  const chmod = route("chmod");
  const archive = route("archive");
  const upload = computed(() => config.value?.upload?.routeId);

  const writableRoute = (id: Ref<string | undefined>) =>
    computed(() => writable.value && Boolean(id.value));
  const canUpload = writableRoute(upload);
  const canMkdir = writableRoute(mkdir);
  const canBulkDelete = writableRoute(remove);
  const canMove = writableRoute(move);
  const canCopy = writableRoute(copy);
  const canChmod = writableRoute(chmod);
  const canArchive = computed(() => Boolean(archive.value));
  const selectable = computed(
    () =>
      canBulkDelete.value ||
      canMove.value ||
      canCopy.value ||
      canChmod.value ||
      canArchive.value,
  );

  const ctx = computed(() => ({
    resource: props.resource,
    record: props.record,
  }));

  function baseParams(): Record<string, string> {
    return { ...(props.source?.params ?? {}), ...controlValues };
  }

  function params(path: string): Record<string, string> {
    return { ...baseParams(), [pathParam.value]: path };
  }

  return {
    config,
    pathParam,
    read,
    download,
    write,
    upload,
    mkdir,
    rename,
    remove,
    move,
    copy,
    chmod,
    archive,
    writable,
    canUpload,
    canMkdir,
    canBulkDelete,
    canMove,
    canCopy,
    canChmod,
    canArchive,
    selectable,
    ctx,
    params,
    baseParams,
  };
}
