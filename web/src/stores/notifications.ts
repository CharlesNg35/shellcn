import { computed, ref } from "vue";
import { defineStore } from "pinia";
import ToastEventBus from "primevue/toasteventbus";
import { registerSessionCleanup } from "./session";

export type NotificationSeverity = "success" | "info" | "warn" | "error";

export interface NotificationEntry {
  id: number;
  severity: NotificationSeverity;
  summary: string;
  detail?: string;
  at: number;
  read: boolean;
}

export interface NotificationInput {
  severity?: NotificationSeverity;
  summary: string;
  detail?: string;
  life?: number;
}

export const MAX_NOTIFICATIONS = 100;

const SEVERITIES: readonly NotificationSeverity[] = [
  "success",
  "info",
  "warn",
  "error",
];

interface ToastMessage {
  severity?: string;
  summary?: string;
  detail?: unknown;
}

function severityOf(value: unknown): NotificationSeverity {
  return SEVERITIES.includes(value as NotificationSeverity)
    ? (value as NotificationSeverity)
    : "info";
}

const defaultLife: Record<NotificationSeverity, number> = {
  success: 3000,
  info: 3000,
  warn: 6000,
  error: 5000,
};

// History of every toast shown this session (newest first), so a message that
// vanished while the user looked away can still be read.
export const useNotificationsStore = defineStore("notifications", () => {
  const items = ref<NotificationEntry[]>([]);
  let nextId = 1;

  const unreadCount = computed(
    () => items.value.filter((item) => !item.read).length,
  );

  function record(payload: unknown): void {
    const message = (payload ?? {}) as ToastMessage;
    const summary = String(message.summary ?? "").trim();
    const detail =
      typeof message.detail === "string" && message.detail.trim()
        ? message.detail.trim()
        : undefined;
    if (!summary && !detail) return;
    const entry: NotificationEntry = {
      id: nextId++,
      severity: severityOf(message.severity),
      summary: summary || (detail ?? ""),
      detail: summary ? detail : undefined,
      at: Date.now(),
      read: false,
    };
    items.value = [entry, ...items.value].slice(0, MAX_NOTIFICATIONS);
  }

  // Shows a toast; the bus subscription records it, so toasts raised through
  // useToast and through this API land in the history the same way.
  function add(input: NotificationInput): void {
    const severity = input.severity ?? "info";
    ToastEventBus.emit("add", {
      severity,
      summary: input.summary,
      detail: input.detail,
      life: input.life ?? defaultLife[severity],
    });
  }

  function markAllRead(): void {
    if (!unreadCount.value) return;
    items.value = items.value.map((item) =>
      item.read ? item : { ...item, read: true },
    );
  }

  function remove(id: number): void {
    items.value = items.value.filter((item) => item.id !== id);
  }

  function clear(): void {
    items.value = [];
  }

  ToastEventBus.on("add", record);
  registerSessionCleanup("notifications", clear);

  return { items, unreadCount, add, record, markAllRead, remove, clear };
});
