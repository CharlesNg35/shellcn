import type { KeepBothMode } from "@/types/projection";
import { computed, ref, watch } from "vue";
import { useConnectionsStore } from "@/stores/connections";
import type { FileFeedback } from "../composables/useFileFeedback";
import { TransferState, type Transfer } from "./types";
import { useTransferStore } from "./useTransferStore";

function plural(n: number, one: string, many: string): string {
  return n === 1 ? one : many;
}

// Reports how each batch of transfers for this connection ended, and holds the
// uploads that would replace existing files until the user decides.
// What the clashing entries are, so a folder is never called a file, and
// one clash is never called "files".
export function conflictNounOf(list: { isDir?: boolean }[]) {
  const one = list.every((t) => t.isDir)
    ? "folder"
    : list.some((t) => t.isDir)
      ? "item"
      : "file";
  const many = `${one}s`;
  return {
    one,
    many,
    count: list.length,
    label: list.length === 1 ? one : many,
  };
}

export function useTransferFeedback(
  connectionId: () => string,
  feedback: FileFeedback,
) {
  const store = useTransferStore();
  const connections = useConnectionsStore();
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
      if ((outcome.kind === "copy" || outcome.kind === "move") && outcome.done)
        feedback.notifySuccess(
          `${outcome.kind === "copy" ? "Copied" : "Moved"} ${outcome.names.join(", ")} to ${connections.byId(outcome.targetConnectionId ?? "")?.name ?? "the other connection"}.`,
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

  const conflictNoun = computed(() => conflictNounOf(conflicts.value));

  const conflictMessage = computed(() => {
    const list = conflicts.value;
    if (!list.length) return "";
    if (list.length === 1)
      return list[0]!.error ?? `${list[0]!.name} already exists`;
    return `${list.length} ${conflictNoun.value.many} already exist here, among them ${list[0]!.name}`;
  });

  // Keep both is offered only when every conflict's route supports it; it is
  // "checked" (best effort) as soon as one of them cannot create exclusively.
  const keepBothMode = computed<KeepBothMode | undefined>(() => {
    const list = conflicts.value;
    if (!list.length || list.some((t) => !t.keepBoth)) return undefined;
    return list.some((t) => t.keepBoth === "checked") ? "checked" : "exclusive";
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
    const skipped = conflicts.value;
    for (const t of skipped) store.remove(t.id);
    raised.value = [];
    if (skipped.length === 1)
      feedback.notifyInfo(
        `Skipped ${skipped[0]!.name}: it already exists there. Nothing was written.`,
      );
    else if (skipped.length > 1)
      feedback.notifyInfo(
        `Skipped ${skipped.length} items that already exist there. Nothing was written for them.`,
      );
  }

  return {
    conflicts,
    conflictMessage,
    conflictNoun,
    keepBothMode,
    replaceConflicts,
    keepBothConflicts,
    skipConflicts,
  };
}
