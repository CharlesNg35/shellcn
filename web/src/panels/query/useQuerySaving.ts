import { ref, type Ref } from "vue";
import type { QueryHistoryItem, SavedQuery } from "@/api/queryHistory";
import { useNotify } from "@/composables/useNotify";
import type { QueryHistory } from "./useQueryHistory";

// useQuerySaving drives the save dialog and the history drawer's edits, each
// with toast feedback. currentText reads the editor's latest text.
export function useQuerySaving(
  history: QueryHistory,
  currentText: () => string,
) {
  const notify = useNotify();
  const saveOpen = ref(false);
  const saveText = ref("");
  const saveDialog: Ref<{ fail: (m: string) => void } | null> = ref(null);

  function openSave(text?: string): void {
    saveText.value = text ?? currentText();
    if (!saveText.value.trim()) {
      notify.info("Nothing to save", "Write a query first.");
      return;
    }
    saveOpen.value = true;
  }

  function suggestName(text: string): string {
    return text.trim().split("\n")[0].slice(0, 60);
  }

  async function saveQuery(name: string): Promise<void> {
    try {
      await history.save(name, saveText.value);
      saveOpen.value = false;
      notify.success("Query saved", name);
    } catch (e) {
      saveDialog.value?.fail((e as Error).message);
    }
  }

  async function overwriteSaved(item: SavedQuery): Promise<void> {
    try {
      await history.overwrite(item, currentText());
      notify.success("Saved query updated", item.name);
    } catch (e) {
      notify.error("Could not update the saved query", (e as Error).message);
    }
  }

  async function guarded(
    action: () => Promise<void>,
    failMessage: string,
  ): Promise<void> {
    try {
      await action();
    } catch (e) {
      notify.error(failMessage, (e as Error).message);
    }
  }

  return {
    saveOpen,
    saveText,
    saveDialog,
    openSave,
    suggestName,
    saveQuery,
    overwriteSaved,
    removeHistory: (item: QueryHistoryItem) =>
      void guarded(() => history.remove(item), "Could not remove the query"),
    clearHistory: () =>
      void guarded(() => history.clear(), "Could not clear the history"),
    unsave: (item: SavedQuery) =>
      void guarded(
        () => history.unsave(item),
        "Could not delete the saved query",
      ),
  };
}
