import { beforeEach, describe, expect, it } from "vitest";
import { createPinia, setActivePinia } from "pinia";
import ToastEventBus from "primevue/toasteventbus";
import { MAX_NOTIFICATIONS, useNotificationsStore } from "./notifications";
import { resetSession } from "./session";

beforeEach(() => {
  setActivePinia(createPinia());
});

describe("notifications store", () => {
  it("records every toast shown through the toast bus, newest first", () => {
    const store = useNotificationsStore();
    ToastEventBus.emit("add", { severity: "success", summary: "Saved" });
    ToastEventBus.emit("add", {
      severity: "error",
      summary: "Failed",
      detail: "boom",
    });
    expect(store.items.map((i) => i.summary)).toEqual(["Failed", "Saved"]);
    expect(store.items[0]).toMatchObject({
      severity: "error",
      detail: "boom",
      read: false,
    });
    expect(store.unreadCount).toBe(2);
  });

  it("add shows a toast and lands in the history", () => {
    const store = useNotificationsStore();
    const shown: unknown[] = [];
    const spy = (m: unknown) => shown.push(m);
    ToastEventBus.on("add", spy);
    store.add({ severity: "warn", summary: "Task finished", detail: "ok" });
    ToastEventBus.off("add", spy);
    expect(shown).toHaveLength(1);
    expect(store.items[0]).toMatchObject({
      severity: "warn",
      summary: "Task finished",
    });
  });

  it("caps the history", () => {
    const store = useNotificationsStore();
    for (let i = 0; i < MAX_NOTIFICATIONS + 5; i++) {
      store.record({ summary: `n${i}` });
    }
    expect(store.items).toHaveLength(MAX_NOTIFICATIONS);
    expect(store.items[0]!.summary).toBe(`n${MAX_NOTIFICATIONS + 4}`);
  });

  it("marks read, removes, clears and ignores empty messages", () => {
    const store = useNotificationsStore();
    store.record({ summary: "" });
    store.record({ detail: "only detail", severity: "bogus" });
    store.record({ summary: "two" });
    expect(store.items[1]).toMatchObject({
      summary: "only detail",
      severity: "info",
    });
    store.markAllRead();
    expect(store.unreadCount).toBe(0);
    store.remove(store.items[0]!.id);
    expect(store.items).toHaveLength(1);
    store.clear();
    expect(store.items).toHaveLength(0);
  });

  it("is wiped on sign-out", () => {
    const store = useNotificationsStore();
    store.record({ summary: "secret thing" });
    resetSession();
    expect(store.items).toHaveLength(0);
  });
});
