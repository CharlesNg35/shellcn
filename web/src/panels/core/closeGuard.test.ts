import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h, nextTick, ref } from "vue";
import { enableAutoUnmount, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import {
  closeScopeKey,
  useCloseConfirm,
  useCloseGuard,
  useDialogOpener,
  useSignOutConfirm,
} from "./closeGuard";
import { useDockStore, type DockItem } from "@/stores/dock";
import { closeScope, useCloseGuardsStore } from "@/stores/closeGuards";

const require = vi.fn();
vi.mock("primevue/useconfirm", () => ({ useConfirm: () => ({ require }) }));

const reason = ref<string | boolean | null>(null);
const Guarded = defineComponent({
  setup() {
    useCloseGuard(() => reason.value);
    const confirmClose = useCloseConfirm();
    const confirmSignOut = useSignOutConfirm();
    const openDialog = useDialogOpener();
    return { confirmClose, confirmSignOut, openDialog };
  },
  render: () => h("div"),
});

type ConfirmClose = (
  scope: string | string[],
  close: () => void | Promise<void>,
) => Promise<boolean>;

const dock = closeScope("dock", "c1", "a");
const view = closeScope("view", "c1", "x");

function mountIn(scope: string | null) {
  return mount(Guarded, {
    global: scope
      ? { provide: { [closeScopeKey as symbol]: () => scope } }
      : {},
  });
}

function confirmCloseOf(w: ReturnType<typeof mountIn>): ConfirmClose {
  return (w.vm as unknown as { confirmClose: ConfirmClose }).confirmClose;
}

enableAutoUnmount(afterEach);

describe("close guards", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    require.mockReset();
    reason.value = null;
  });

  it("closes at once when nothing in the tab objects", async () => {
    const close = vi.fn();
    await expect(confirmCloseOf(mountIn(dock))(dock, close)).resolves.toBe(
      true,
    );
    expect(close).toHaveBeenCalled();
    expect(require).not.toHaveBeenCalled();
  });

  it("asks before closing a tab whose panel objects, and only then closes", async () => {
    const w = mountIn(dock);
    reason.value = "An open transaction is rolled back.";
    await nextTick();
    expect(useCloseGuardsStore().reasonsFor(dock)).toEqual([
      "An open transaction is rolled back.",
    ]);
    const close = vi.fn();
    const closing = confirmCloseOf(w)(dock, close);
    expect(close).not.toHaveBeenCalled();
    expect(require).toHaveBeenCalledWith(
      expect.objectContaining({
        message: expect.stringContaining("open transaction"),
      }),
    );
    require.mock.calls[0][0].accept();
    await expect(closing).resolves.toBe(true);
    expect(close).toHaveBeenCalled();
  });

  it("resolves false and keeps the tab when the user keeps it open", async () => {
    const w = mountIn(dock);
    reason.value = true;
    await nextTick();
    const close = vi.fn();
    const closing = confirmCloseOf(w)(dock, close);
    require.mock.calls[0][0].reject();
    await expect(closing).resolves.toBe(false);
    expect(close).not.toHaveBeenCalled();
  });

  it("treats a plain dirty flag as unsaved changes", async () => {
    mountIn(view);
    reason.value = true;
    await nextTick();
    expect(useCloseGuardsStore().reasonsFor(view)).toEqual([
      "This tab has unsaved changes.",
    ]);
  });

  it("answers which tabs and connections are guarded", async () => {
    mountIn(view);
    reason.value = "Unsaved changes.";
    await nextTick();
    const store = useCloseGuardsStore();
    expect(store.isGuarded(view)).toBe(true);
    expect(store.isGuarded(dock)).toBe(false);
    expect(store.reasonsForConnection("c1")).toEqual(["Unsaved changes."]);
    expect(store.reasonsForConnection("c2")).toEqual([]);
  });

  it("drops a panel's objection when it no longer objects or unmounts", async () => {
    reason.value = "Unsaved changes.";
    const w = mountIn(view);
    await nextTick();
    const store = useCloseGuardsStore();
    expect(store.reasonsFor(view)).toHaveLength(1);
    reason.value = null;
    await nextTick();
    expect(store.reasonsFor(view)).toHaveLength(0);
    reason.value = "Unsaved changes.";
    await nextTick();
    w.unmount();
    expect(store.reasonsFor(view)).toHaveLength(0);
  });

  it("is inert outside a closable tab", async () => {
    reason.value = "Unsaved changes.";
    mountIn(null);
    await nextTick();
    expect(useCloseGuardsStore().reasons).toEqual({});
  });

  it("asks before signing out while any connection holds guarded work", async () => {
    const w = mountIn(view);
    reason.value = "An open transaction is rolled back.";
    await nextTick();
    const signOut = vi.fn();
    const { confirmSignOut } = w.vm as unknown as {
      confirmSignOut: (signOut: () => void) => Promise<boolean>;
    };
    const signing = confirmSignOut(signOut);
    expect(require).toHaveBeenCalledWith(
      expect.objectContaining({
        acceptProps: expect.objectContaining({ label: "Sign out" }),
      }),
    );
    require.mock.calls[0][0].reject();
    await expect(signing).resolves.toBe(false);
    expect(signOut).not.toHaveBeenCalled();
  });

  it("asks before a new dialog replaces a guarded one", async () => {
    const dialog = closeScope("dialog", "c1", "dialog");
    const w = mountIn(dialog);
    const first: DockItem = {
      id: "first",
      title: "First",
      panel: "form",
      source: { routeId: "x" },
    };
    const next: DockItem = {
      id: "next",
      title: "Next",
      panel: "form",
      source: { routeId: "x" },
    };
    const dockStore = useDockStore();
    dockStore.openDialog("c1", first);
    const { openDialog } = w.vm as unknown as {
      openDialog: (id: string, item: DockItem) => Promise<boolean>;
    };

    reason.value = true;
    await nextTick();
    const opening = openDialog("c1", next);
    require.mock.calls[0][0].reject();
    await expect(opening).resolves.toBe(false);
    expect(dockStore.state("c1").dialog?.id).toBe("first");

    reason.value = null;
    await nextTick();
    await expect(openDialog("c1", next)).resolves.toBe(true);
    expect(dockStore.state("c1").dialog?.id).toBe("next");
  });
});
