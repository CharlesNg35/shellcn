import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h, nextTick, ref } from "vue";
import { enableAutoUnmount, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { closeScopeKey, useCloseConfirm, useCloseGuard } from "./closeGuard";
import { closeScope, useCloseGuardsStore } from "@/stores/closeGuards";

const require = vi.fn();
vi.mock("primevue/useconfirm", () => ({ useConfirm: () => ({ require }) }));

const reason = ref<string | boolean | null>(null);
const Guarded = defineComponent({
  setup() {
    useCloseGuard(() => reason.value);
    const confirmClose = useCloseConfirm();
    return { confirmClose };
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
});
