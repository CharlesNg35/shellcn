import { defineStore } from "pinia";
import { ref } from "vue";
import { registerSessionCleanup } from "./session";

// Query editor tabs that hold an open database transaction, per connection.
// Closing the connection session rolls those transactions back, so callers
// ask before disconnecting and never evict such a session on their own.
export const useOpenTransactionsStore = defineStore("openTransactions", () => {
  const open = ref<Record<string, string[]>>({});

  function set(connectionId: string, panelId: string, inTransaction: boolean) {
    const panels = (open.value[connectionId] ?? []).filter(
      (id) => id !== panelId,
    );
    if (inTransaction) panels.push(panelId);
    if (panels.length) {
      open.value = { ...open.value, [connectionId]: panels };
      return;
    }
    const next = { ...open.value };
    delete next[connectionId];
    open.value = next;
  }

  function has(connectionId: string): boolean {
    return (open.value[connectionId]?.length ?? 0) > 0;
  }

  function reset(): void {
    open.value = {};
  }

  registerSessionCleanup("openTransactions", reset);

  return { open, set, has, reset };
});
