import { computed, ref, watch } from "vue";
import type { FileFeedback } from "../composables/useFileFeedback";
import { TransferState, type Transfer } from "./types";
import { useTransferStore } from "./useTransferStore";

function plural(n: number, one: string, many: string): string {
  return n === 1 ? one : many;
}

// Reports how each batch of transfers for this connection ended, and holds the
// uploads that would replace existing files until the user decides.
export function useTransferFeedback(
  connectionId: () => string,
  feedback: FileFeedback,
) {
  const store = useTransferStore();
  const raised = ref<Transfer[]>([]);
  // A conflict replaced or removed from the transfer list no longer asks.
  const conflicts = computed(() =>
    raised.value.filter(
      (t) => t.state === TransferState.Conflict && store.transfers.includes(t),
    ),
  );

  watch(
    () => store.settled,
    (outcome) => {
      if (!outcome || outcome.connectionId !== connectionId()) return;
      if (outcome.kind === "upload" && outcome.done)
        feedback.notifySuccess(
          `Uploaded ${outcome.done} ${plural(outcome.done, "file", "files")}.`,
        );
      if (outcome.kind === "upload" && outcome.cancelled && !outcome.done)
        feedback.notifyInfo("Upload cancelled. Nothing was written.");
      if (outcome.failed.length) {
        const [first] = outcome.failed;
        const more = outcome.failed.length - 1;
        feedback.notifyError(
          new Error(
            `${first!.name}: ${first!.error ?? "failed"}${more ? ` (and ${more} more)` : ""}`,
          ),
        );
      }
      if (outcome.conflicts.length)
        raised.value = [...conflicts.value, ...outcome.conflicts];
    },
  );

  const conflictMessage = computed(() => {
    const list = conflicts.value;
    if (!list.length) return "";
    if (list.length === 1)
      return list[0]!.error ?? `${list[0]!.name} already exists`;
    return `${list.length} files already exist here, among them ${list[0]!.name}`;
  });

  function replaceConflicts(): void {
    for (const t of conflicts.value) store.replace(t.id);
    raised.value = [];
  }

  function keepBothConflicts(): void {
    for (const t of conflicts.value) store.keepBoth(t.id);
    raised.value = [];
  }

  function skipConflicts(): void {
    for (const t of conflicts.value) store.remove(t.id);
    raised.value = [];
  }

  return {
    conflicts,
    conflictMessage,
    replaceConflicts,
    keepBothConflicts,
    skipConflicts,
  };
}
