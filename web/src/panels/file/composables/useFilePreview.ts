import { computed, ref, shallowRef } from "vue";
import { fetchDoc, routeURL, runAction } from "@/api/dataSource";
import type { FileContent, FileEntry } from "@/types/projection";
import { useDirtyGuard } from "../../shared/useDirtyGuard";
import { useCloseGuard } from "@/panels/core/closeGuard";
import { languageFor, viewerFor } from "../fileTypes";
import type { PrivilegedSave } from "../../shared/usePrivilegedSave";
import type { FileFeedback } from "./useFileFeedback";
import type { FileRoutes } from "./useFileRoutes";

export interface FilePreviewOptions {
  connectionId: () => string;
  routes: FileRoutes;
  feedback: FileFeedback;
  afterSave: (entry: FileEntry) => Promise<void>;
  // privileged asks for the typed name before the first save of each opened
  // file; editing waits until it knows whether the write route needs it.
  privileged: Pick<PrivilegedSave, "ready" | "confirm">;
}

const STREAMED_VIEWERS = new Set(["image", "pdf", "audio", "video"]);

export function useFilePreview(options: FilePreviewOptions) {
  const { routes, feedback } = options;
  const selected = shallowRef<FileEntry | null>(null);
  const content = shallowRef<FileContent | null>(null);
  const editContent = ref("");
  const loading = ref(false);
  const error = ref<string | null>(null);
  let request = 0;
  let confirmedPath: string | null = null;

  const canEdit = computed(
    () =>
      routes.canWrite.value &&
      content.value?.encoding === "utf8" &&
      !content.value.truncated &&
      Boolean(selected.value) &&
      !selected.value?.isDir &&
      options.privileged.ready.value,
  );
  const dirty = computed(
    () => canEdit.value && editContent.value !== (content.value?.content ?? ""),
  );
  const language = computed(() => languageFor(selected.value?.name ?? ""));

  const { confirmBeforeDiscard } = useDirtyGuard({
    isDirty: () => dirty.value,
    header: "Discard unsaved file changes?",
    message: "This file has unsaved changes. Discard them and continue?",
  });
  useCloseGuard(() => (dirty.value ? "The file has unsaved changes." : null));

  function entryURL(entry: FileEntry, extra: Record<string, string> = {}) {
    return routeURL(
      options.connectionId(),
      routes.download.value!,
      routes.ctx.value,
      { ...routes.params(entry.path), ...extra },
    );
  }

  const downloadHref = computed(() => {
    const entry = selected.value;
    if (!routes.download.value || !entry || entry.isDir) return "";
    return entryURL(entry);
  });
  const streamSrc = computed(() => {
    const entry = selected.value;
    if (!routes.download.value || !entry || entry.isDir) return "";
    return entryURL(entry, { inline: "1" });
  });

  // A listing reload resets the preview too, so only opening another file
  // forgets that this one's save was confirmed.
  function reset(): void {
    request += 1;
    selected.value = null;
    content.value = null;
    loading.value = false;
    error.value = null;
  }

  // load=false only marks the entry, for when no preview is on screen; load()
  // fetches it later if the preview opens.
  async function select(entry: FileEntry, load = true): Promise<void> {
    const current = ++request;
    if (entry.path !== confirmedPath) confirmedPath = null;
    selected.value = entry;
    content.value = null;
    loading.value = false;
    error.value = null;
    editContent.value = "";
    if (entry.isDir || !load) return;
    if (STREAMED_VIEWERS.has(viewerFor(entry.name, entry.mime))) {
      content.value = { path: entry.path, mime: entry.mime, size: entry.size };
      return;
    }
    if (!routes.read.value) return;
    loading.value = true;
    try {
      const loaded = await fetchDoc<FileContent>(
        options.connectionId(),
        { routeId: routes.read.value, params: routes.params(entry.path) },
        routes.ctx.value,
      );
      if (current !== request || selected.value?.path !== entry.path) return;
      content.value = loaded;
      editContent.value = loaded.content ?? "";
    } catch (e) {
      if (current !== request || selected.value?.path !== entry.path) return;
      error.value = (e as Error).message;
    } finally {
      if (current === request) loading.value = false;
    }
  }

  async function load(): Promise<void> {
    const entry = selected.value;
    if (entry && !content.value && !loading.value && !error.value)
      await select(entry);
  }

  async function save(): Promise<void> {
    const routeId = routes.write.value;
    const entry = selected.value;
    if (!routeId || !entry || !dirty.value) return;
    if (confirmedPath !== entry.path) {
      if (!(await options.privileged.confirm(routeId))) return;
      confirmedPath = entry.path;
    }
    await feedback.run(
      "save",
      async () => {
        await runAction(
          options.connectionId(),
          routeId,
          routes.ctx.value,
          { content: editContent.value },
          routes.params(entry.path),
          "PUT",
        );
        if (content.value) {
          content.value = {
            ...content.value,
            content: editContent.value,
            size: editContent.value.length,
            truncated: false,
          };
        }
      },
      { success: "Saved.", after: () => options.afterSave(entry) },
    );
  }

  return {
    selected,
    content,
    editContent,
    loading,
    error,
    canEdit,
    dirty,
    language,
    downloadHref,
    streamSrc,
    confirmBeforeDiscard,
    reset,
    select,
    load,
    save,
    urlFor: (entry: FileEntry) => entryURL(entry),
  };
}
