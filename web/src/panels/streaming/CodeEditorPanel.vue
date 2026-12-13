<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from "vue";
import Button from "primevue/button";
import Dialog from "primevue/dialog";
import { fetchDoc, runAction, watch as watchResource } from "@/api/dataSource";
import { ApiError } from "@/api/client";
import type { CodeEditorConfig, ResourceEvent } from "@/types/projection";
import type { PanelProps } from "../core/types";
import PanelError from "../shared/PanelError.vue";
import AdminSettingsLink from "../shared/AdminSettingsLink.vue";
import SkeletonList from "@/components/SkeletonList.vue";
import { useTheme } from "@/composables/useTheme";
import type { CodeMirrorEditor } from "@/codemirror";
import AppIcon from "@/components/AppIcon.vue";
import AppAlert from "@/components/AppAlert.vue";
import CodeDiffView from "../shared/CodeDiffView.vue";
import { dialogRoot } from "@/primevue/preset";
import { useDirtyGuard } from "../shared/useDirtyGuard";
import { useCloseGuard } from "../core/closeGuard";
import { useNotify } from "@/composables/useNotify";
import { useConnectionInvalidationRefresh } from "../shared/useConnectionInvalidationRefresh";
import PrivilegedSaveDialog from "../shared/PrivilegedSaveDialog.vue";
import { usePrivilegedSave } from "../shared/usePrivilegedSave";

const props = defineProps<PanelProps>();
const emit = defineEmits<{ close: [] }>();
const notify = useNotify();

function fillResponse(
  template: string | undefined,
  result: Record<string, unknown>,
): string | undefined {
  return template?.replace(/\$\{response\.([^}]+)\}/g, (_, key) =>
    String(result[key] ?? ""),
  );
}

const text = ref("");
const loading = ref(true);
const error = ref<string | null>(null);
// off: the connection cannot serve this document until it is configured (501),
// which retrying does not change.
const off = ref(false);
const container = ref<HTMLElement | null>(null);
const useFallback = ref(false);
const saving = ref(false);
const saveError = ref<string | null>(null);
const saved = ref(false);
const conflict = ref(false);
const originalText = ref("");
const showDiff = ref(false);
const reviewWarnings = ref<string[]>([]);
const reviewing = ref(false);
const externalChanged = ref(false);
const deletedOnServer = ref(false);
const serverContent = ref<string | null>(null);
const previewing = ref(false);
const diffOriginal = ref("");
const diffModified = ref("");
const diffOriginalLabel = ref("Loaded");
const diffModifiedLabel = ref("Edited");
let stopWatch: (() => void) | null = null;
let editor: CodeMirrorEditor | null = null;
let codeMirror: typeof import("@/codemirror") | null = null;
let loadRequest = 0;
const editorConfig = computed(
  () => props.config as CodeEditorConfig | undefined,
);
const { isDark } = useTheme();

const language = computed(() => editorConfig.value?.language ?? "plaintext");
const saveRouteId = computed(() => editorConfig.value?.saveRouteId);
const saveLabel = computed(() => editorConfig.value?.saveLabel || "Save");
const reviewFirst = computed(() =>
  Boolean(editorConfig.value?.reviewBeforeSave),
);
const privilegedSave = usePrivilegedSave(props, () => saveLabel.value);
const editable = computed(() => Boolean(saveRouteId.value));
const canPreview = computed(() =>
  Boolean(
    editable.value &&
    editorConfig.value?.dryRunKey &&
    editorConfig.value?.refreshField,
  ),
);
const changed = computed(() => text.value !== originalText.value);
// Re-saving identical content is pointless when editing an existing object; a
// create/template editor may still submit its starting content as-is.
const requiresChange = computed(
  () =>
    editable.value &&
    props.source != null &&
    editorConfig.value?.initialContent === undefined,
);
useCloseGuard(() =>
  editable.value && changed.value ? "The editor has unsaved changes." : null,
);

const { confirmBeforeDiscard } = useDirtyGuard({
  isDirty: () => editable.value && changed.value,
  header: "Discard unsaved editor changes?",
  message: "This editor has unsaved changes. Discard them and reload?",
});
const diffDialogStyle = { width: "88vw" };
// The diff is as tall as its longer side, up to most of the viewport, so a
// short review does not open a mostly empty dialog.
const diffHeight = computed(() => {
  const lines = Math.max(
    diffOriginal.value.split("\n").length,
    diffModified.value.split("\n").length,
  );
  return { height: `max(12rem, min(76vh, 56rem, ${lines * 20 + 48}px))` };
});
const diffDialogBreakpoints = { "1199px": "94vw", "575px": "100vw" };
const diffDialogPt = {
  root: dialogRoot("max-w-6xl"),
  content: "min-h-0 overflow-hidden p-0",
};
const diffDialogCloseButtonProps = {
  "aria-label": "Close diff review",
  title: "Close diff review",
};

async function load(): Promise<void> {
  const request = ++loadRequest;
  loading.value = true;
  const initial = editorConfig.value?.initialContent;
  if (initial !== undefined) {
    text.value = initial;
    originalText.value = initial;
    error.value = null;
    await mountEditor(request);
    return;
  }
  if (!props.source) {
    error.value = null;
    await mountEditor(request);
    return;
  }
  error.value = null;
  off.value = false;
  try {
    // A load failure is shown in the panel with a retry, not as a toast.
    const doc = await fetchDoc(
      props.connectionId,
      props.source,
      { resource: props.resource, record: props.record },
      { handled: true },
    );
    if (request !== loadRequest) return;
    text.value = typeof doc === "string" ? doc : JSON.stringify(doc, null, 2);
    originalText.value = text.value;
  } catch (e) {
    if (request !== loadRequest) return;
    error.value = (e as Error).message;
    off.value = e instanceof ApiError && e.status === 501;
    loading.value = false;
    return;
  }
  await mountEditor(request);
}

async function guardedLoad(): Promise<void> {
  await confirmBeforeDiscard(load);
}

useConnectionInvalidationRefresh({
  connectionId: () => props.connectionId,
  refresh: load,
  canRefresh: () =>
    !changed.value &&
    !saving.value &&
    !previewing.value &&
    !showDiff.value &&
    !loading.value,
});

// onServerPush updates the editor in place when clean, and stashes the change
// behind a notice when the user has unsaved edits so work is never clobbered.
function onServerPush(ev: ResourceEvent): void {
  if (ev.type === "deleted") {
    deletedOnServer.value = true;
    return;
  }
  deletedOnServer.value = false;
  if (typeof ev.resource === "string") acceptServerText(ev.resource);
}

function acceptServerText(next: string): void {
  syncTextFromEditor();
  if (next === originalText.value) return;
  if (!changed.value) {
    originalText.value = next;
    text.value = next;
    externalChanged.value = false;
    serverContent.value = null;
    return;
  }
  serverContent.value = next;
  externalChanged.value = true;
}

function reloadFromServer(): void {
  if (serverContent.value !== null) {
    originalText.value = serverContent.value;
    text.value = serverContent.value;
    serverContent.value = null;
  }
  externalChanged.value = false;
  saved.value = false;
}

// A reopened watch may have missed pushes; the current document goes through
// the same path as a push, so unsaved edits are never overwritten. A resync
// during a load or save waits for it rather than being dropped.
let resyncPending = false;

async function resyncFromServer(): Promise<void> {
  if (!props.source) return;
  if (loading.value || saving.value) {
    resyncPending = true;
    return;
  }
  try {
    const doc = await fetchDoc(props.connectionId, props.source, {
      resource: props.resource,
      record: props.record,
    });
    acceptServerText(
      typeof doc === "string" ? doc : JSON.stringify(doc, null, 2),
    );
  } catch {
    return;
  }
}

watch(
  () => loading.value || saving.value,
  (busy) => {
    if (busy || !resyncPending) return;
    resyncPending = false;
    void resyncFromServer();
  },
);

function startWatch(): void {
  const source = editorConfig.value?.watch;
  if (stopWatch || !source) return;
  stopWatch = watchResource(
    props.connectionId,
    source,
    { resource: props.resource, record: props.record },
    onServerPush,
    { onResync: () => void resyncFromServer() },
  );
}

function stopWatching(): void {
  stopWatch?.();
  stopWatch = null;
}

async function mountEditor(request = loadRequest): Promise<void> {
  await nextTick();
  if (request !== loadRequest) return;
  if (!container.value) {
    useFallback.value = true;
    loading.value = false;
    return;
  }
  try {
    const helpers = await import("@/codemirror");
    if (request !== loadRequest) return;
    codeMirror = helpers;
    editor?.view.destroy();
    editor = helpers.createCodeMirrorEditor(container.value, {
      value: text.value,
      language: language.value,
      readOnly: !editable.value,
      ariaLabel: "Code editor",
      onChange(value) {
        text.value = value;
        saved.value = false;
      },
    });
  } catch {
    if (request !== loadRequest) return;
    useFallback.value = true;
  } finally {
    if (request === loadRequest) loading.value = false;
  }
}

function syncTextFromEditor(): void {
  if (editor) text.value = codeMirror?.editorValue(editor) ?? text.value;
}

function saveBody(extra?: Record<string, unknown>): Record<string, unknown> {
  const bodyKey = editorConfig.value?.saveBodyKey;
  const base = bodyKey
    ? {
        ...(editorConfig.value?.saveExtra ?? {}),
        [bodyKey]: JSON.parse(text.value),
      }
    : { content: text.value };
  const originalKey = editorConfig.value?.originalKey;
  const original =
    originalKey && props.source ? { [originalKey]: originalText.value } : {};
  return { ...base, ...original, ...(extra ?? {}) };
}

// saveFromReview applies what the review dialog just showed.
async function saveFromReview(): Promise<void> {
  showDiff.value = false;
  await save();
}

// review prefers a dry-run server preview (would-be result after defaulting),
// falling back to the local edited-vs-loaded diff when it's unavailable or fails.
async function review(): Promise<void> {
  syncTextFromEditor();
  saveError.value = null;
  diffOriginal.value = originalText.value;
  diffModified.value = text.value;
  diffOriginalLabel.value = "Loaded";
  diffModifiedLabel.value = "Edited";
  reviewWarnings.value = [];
  reviewing.value = true;

  if (canPreview.value) {
    const preview = await dryRun();
    // A server rejection is shown inline; don't open a local diff that would imply
    // the change is valid.
    if (saveError.value) return;
    if (preview !== null) {
      diffModified.value = preview;
      diffOriginalLabel.value = "Live";
      diffModifiedLabel.value = "Preview";
    }
  }
  showDiff.value = true;
}

// dryRun returns the server's would-be content, or null on unavailable/failure
// (surfacing the error, e.g. a validation rejection).
async function dryRun(): Promise<string | null> {
  const routeId = saveRouteId.value;
  const dryRunKey = editorConfig.value?.dryRunKey;
  const refreshField = editorConfig.value?.refreshField;
  if (!routeId || !dryRunKey || !refreshField) return null;
  previewing.value = true;
  try {
    const result = await runAction(
      props.connectionId,
      routeId,
      { resource: props.resource, record: props.record },
      saveBody({ [dryRunKey]: true }),
      editorConfig.value?.saveParams ?? props.source?.params ?? {},
      editorConfig.value?.saveMethod ?? "PUT",
    );
    reviewWarnings.value = warningsOf(result);
    const content = result[refreshField];
    return typeof content === "string" ? content : null;
  } catch (e) {
    saveError.value = (e as Error).message;
    return null;
  } finally {
    previewing.value = false;
  }
}

function warningsOf(result: Record<string, unknown>): string[] {
  const field = editorConfig.value?.warningsField;
  const list = field ? result[field] : undefined;
  return Array.isArray(list)
    ? list.filter((w): w is string => typeof w === "string")
    : [];
}

// compareWithServer diffs the live object against the user's edits after a
// conflicting save, without touching the editor content.
async function compareWithServer(): Promise<void> {
  if (!props.source) return;
  syncTextFromEditor();
  try {
    const doc = await fetchDoc(props.connectionId, props.source, {
      resource: props.resource,
      record: props.record,
    });
    diffOriginal.value =
      typeof doc === "string" ? doc : JSON.stringify(doc, null, 2);
    diffModified.value = text.value;
    reviewing.value = false;
    diffOriginalLabel.value = "Server";
    diffModifiedLabel.value = "Yours";
    showDiff.value = true;
  } catch (e) {
    saveError.value = (e as Error).message;
  }
}

async function reloadAfterConflict(): Promise<void> {
  await confirmBeforeDiscard(async () => {
    conflict.value = false;
    saveError.value = null;
    await load();
  });
}

async function save(force = false): Promise<void> {
  const routeId = saveRouteId.value;
  if (!routeId) return;
  if (!(await privilegedSave.confirm(routeId))) return;
  syncTextFromEditor();
  saving.value = true;
  saveError.value = null;
  conflict.value = false;
  try {
    const result = await runAction(
      props.connectionId,
      routeId,
      { resource: props.resource, record: props.record },
      saveBody(force ? { force: true } : undefined),
      editorConfig.value?.saveParams ?? props.source?.params ?? {},
      editorConfig.value?.saveMethod ?? "PUT",
    );
    // Reset the baseline to the server's canonical content so the next save and
    // the live watch reconcile against exactly what was persisted.
    const refreshField = editorConfig.value?.refreshField;
    const fresh = refreshField ? result[refreshField] : undefined;
    if (typeof fresh === "string") {
      text.value = fresh;
      originalText.value = fresh;
    } else {
      originalText.value = text.value;
    }
    externalChanged.value = false;
    serverContent.value = null;
    showDiff.value = false;
    // One success channel: a toast when the dialog closes (the inline pill wouldn't
    // be seen), otherwise the inline pill for an in-tab editor.
    if (editorConfig.value?.saveDismiss === "close") {
      const toast = editorConfig.value?.saveToast;
      if (toast) {
        notify.success(
          toast.summary || "Saved",
          fillResponse(toast.detail, result),
        );
      }
      emit("close");
    } else {
      saved.value = true;
    }
  } catch (e) {
    if (e instanceof ApiError && e.status === 409) {
      conflict.value = true;
    } else {
      saveError.value = (e as Error).message;
    }
  } finally {
    saving.value = false;
  }
}

onMounted(async () => {
  await load();
  startWatch();
});
// The key is a string so a refreshed row of the same resource (e.g. after this
// very save) does not count as a new document; the content watch and the save
// conflict check cover changes to the document itself.
watch(
  () =>
    JSON.stringify([
      props.connectionId,
      props.resource?.uid,
      props.source?.routeId,
      props.source?.params ?? {},
      props.resource?.uid ? null : (props.record ?? {}),
      editorConfig.value?.initialContent,
    ]),
  guardedLoad,
);
watch(language, (next) => {
  codeMirror?.setEditorLanguage(editor, next);
});
watch(editable, (next) => {
  codeMirror?.setEditorReadOnly(editor, !next);
});
watch(text, (value) => {
  codeMirror?.setEditorValue(editor, value);
});
watch(isDark, () => {
  codeMirror?.syncCodeMirrorTheme(editor);
});
onUnmounted(() => {
  loadRequest += 1;
  stopWatching();
  try {
    editor?.view.destroy();
  } catch {
    /* already disposed */
  }
  editor = null;
});
</script>

<template>
  <div class="flex h-full flex-col">
    <div
      v-if="editable && !off"
      class="flex items-center justify-between gap-2 border-b border-surface-200 px-3 py-2 dark:border-surface-800"
    >
      <span
        class="min-w-0 truncate rounded bg-surface-100 px-1.5 py-0.5 font-mono text-[11px] font-medium tracking-wide text-surface-600 uppercase dark:bg-surface-800 dark:text-surface-300"
        :title="`Language: ${language}`"
        >{{ language }}</span
      >
      <div class="flex min-w-0 flex-1 items-center justify-end gap-2">
        <span
          v-if="saved && !changed && !saveError"
          role="status"
          class="min-w-0 truncate text-xs font-medium text-green-700 dark:text-green-400"
          >{{ editorConfig?.saveToast?.summary ?? "Saved" }}</span
        >
        <Button
          v-if="changed && !reviewFirst"
          type="button"
          severity="secondary"
          variant="outlined"
          size="small"
          class="shrink-0"
          :loading="previewing"
          aria-label="Review changes"
          @click="review"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'git-compare' }"
            :size="14"
          />
          Review changes
        </Button>
        <Button
          type="button"
          :label="saveLabel"
          class="shrink-0"
          data-test="editor-save"
          :loading="saving || (reviewFirst && previewing)"
          :disabled="
            saving ||
            !privilegedSave.ready.value ||
            ((requiresChange || reviewFirst) && !changed)
          "
          @click="reviewFirst ? review() : save()"
        />
      </div>
    </div>
    <div
      v-if="saveError"
      role="alert"
      data-test="editor-save-error"
      class="flex items-start justify-between gap-2 border-b border-red-300 bg-red-50 px-3 py-2 text-sm text-red-700 dark:border-red-800 dark:bg-red-950 dark:text-red-300"
    >
      <pre
        class="m-0 max-h-40 min-w-0 flex-1 overflow-auto font-mono text-xs leading-relaxed whitespace-pre-wrap"
        >{{ saveError }}</pre>
      <Button
        type="button"
        severity="secondary"
        variant="text"
        size="small"
        aria-label="Dismiss error"
        class="shrink-0"
        @click="saveError = null"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'x' }" :size="14" />
      </Button>
    </div>
    <div
      v-if="externalChanged"
      class="flex flex-wrap items-center justify-between gap-2 border-b border-amber-300 bg-amber-50 px-3 py-2 text-sm text-amber-800 dark:border-amber-700 dark:bg-amber-950 dark:text-amber-200"
    >
      <span class="min-w-0"
        >This object changed on the server while you have unsaved edits.</span
      >
      <div class="flex shrink-0 items-center gap-2">
        <Button
          type="button"
          severity="secondary"
          size="small"
          label="Reload"
          @click="reloadFromServer"
        />
        <Button
          type="button"
          severity="secondary"
          variant="text"
          size="small"
          label="Keep editing"
          @click="externalChanged = false"
        />
      </div>
    </div>
    <div
      v-if="conflict"
      role="alert"
      data-test="save-conflict"
      class="flex flex-wrap items-center justify-between gap-2 border-b border-amber-300 bg-amber-50 px-3 py-2 text-sm text-amber-800 dark:border-amber-700 dark:bg-amber-950 dark:text-amber-200"
    >
      <span class="min-w-0"
        >Not saved: this object changed on the server since you loaded it.</span
      >
      <div class="flex shrink-0 items-center gap-2">
        <Button
          v-if="source"
          type="button"
          severity="secondary"
          size="small"
          label="Compare"
          @click="compareWithServer"
        />
        <Button
          type="button"
          severity="secondary"
          size="small"
          label="Reload"
          @click="reloadAfterConflict"
        />
        <Button
          type="button"
          severity="danger"
          size="small"
          label="Overwrite"
          :loading="saving"
          :disabled="!privilegedSave.ready.value"
          @click="save(true)"
        />
      </div>
    </div>
    <div
      v-if="deletedOnServer"
      class="border-b border-red-300 bg-red-50 px-3 py-2 text-sm text-red-700 dark:border-red-800 dark:bg-red-950 dark:text-red-300"
    >
      This object no longer exists on the server.
    </div>
    <SkeletonList v-if="loading" />
    <PanelError
      v-else-if="error"
      :message="error"
      :tone="off ? 'info' : 'error'"
      retryable
      @retry="guardedLoad"
    >
      <AdminSettingsLink v-if="off" :connection-id="connectionId" />
    </PanelError>
    <textarea
      v-else-if="useFallback && editable"
      v-model="text"
      class="min-h-0 flex-1 resize-none bg-surface-0 p-4 font-mono text-xs leading-relaxed outline-none dark:bg-surface-950"
    />
    <pre
      v-else-if="useFallback"
      class="m-0 min-h-0 flex-1 overflow-auto p-4 font-mono text-xs leading-relaxed text-surface-700 dark:text-surface-200"
      >{{ text }}</pre>
    <div
      v-show="!loading && !error && !useFallback"
      ref="container"
      class="shellcn-codemirror-host min-h-0 flex-1"
    />
    <Dialog
      v-model:visible="showDiff"
      modal
      header="Review changes"
      :style="diffDialogStyle"
      :breakpoints="diffDialogBreakpoints"
      :pt="diffDialogPt"
      :close-button-props="diffDialogCloseButtonProps"
    >
      <div
        v-if="reviewing && (reviewWarnings.length || editorConfig?.reviewNote)"
        class="flex flex-col gap-2 border-b border-surface-200 p-3 dark:border-surface-800"
        data-test="review-notes"
      >
        <AppAlert
          v-if="reviewWarnings.length"
          tone="warning"
          :title="
            reviewWarnings.length === 1
              ? 'Check warning'
              : `${reviewWarnings.length} check warnings`
          "
          data-test="review-warnings"
        >
          <ul class="m-0 list-disc pl-5">
            <li v-for="(w, i) in reviewWarnings" :key="i">{{ w }}</li>
          </ul>
        </AppAlert>
        <AppAlert v-if="editorConfig?.reviewNote" tone="neutral">
          {{ editorConfig.reviewNote }}
        </AppAlert>
      </div>
      <div class="min-h-0" :style="diffHeight">
        <CodeDiffView
          :original="diffOriginal"
          :modified="diffModified"
          :language="language"
          :original-label="diffOriginalLabel"
          :modified-label="diffModifiedLabel"
          collapse-unchanged
        />
      </div>
      <template v-if="editable && changed" #footer>
        <Button
          type="button"
          severity="secondary"
          variant="text"
          label="Keep editing"
          @click="showDiff = false"
        />
        <Button
          type="button"
          :label="saveLabel"
          data-test="review-save"
          :loading="saving"
          :disabled="saving || !privilegedSave.ready.value"
          @click="saveFromReview"
        />
      </template>
    </Dialog>
    <PrivilegedSaveDialog
      :save="privilegedSave"
      :connection-id="connectionId"
      :resource="resource"
      :record="record"
    />
  </div>
</template>
