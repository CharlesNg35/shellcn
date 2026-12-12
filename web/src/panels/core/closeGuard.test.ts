import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h, nextTick, ref } from "vue";
import { enableAutoUnmount, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import {
  closeScopeKey,
  useCloseConfirm,
  useCloseGuard,
  useCloseGuardsStore,
} from "./closeGuard";

const require = vi.fn();
vi.mock("primevue/useconfirm", () => ({ useConfirm: () => ({ require }) }));

const reason = ref<string | null>(null);
const Guarded = defineComponent({
  setup() {
    useCloseGuard(() => reason.value);
    const confirmClose = useCloseConfirm();
    return { confirmClose };
  },
  render: () => h("div"),
});

type ConfirmClose = (scope: string, close: () => void) => void;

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

  it("closes at once when nothing in the tab objects", () => {
    const close = vi.fn();
    confirmCloseOf(mountIn("dock:c1:a"))("dock:c1:a", close);
    expect(close).toHaveBeenCalled();
    expect(require).not.toHaveBeenCalled();
  });

  it("asks before closing a tab whose panel objects, and only then closes", async () => {
    const w = mountIn("dock:c1:a");
    reason.value = "An open transaction is rolled back.";
    await nextTick();
    expect(useCloseGuardsStore().reasonsFor("dock:c1:a")).toEqual([
      "An open transaction is rolled back.",
    ]);
    const close = vi.fn();
    confirmCloseOf(w)("dock:c1:a", close);
    expect(close).not.toHaveBeenCalled();
    expect(require).toHaveBeenCalledWith(
      expect.objectContaining({
        message: expect.stringContaining("open transaction"),
      }),
    );
    require.mock.calls[0][0].accept();
    expect(close).toHaveBeenCalled();
  });

  it("drops a panel's objection when it no longer objects or unmounts", async () => {
    reason.value = "Unsaved changes.";
    const w = mountIn("view:c1:x");
    await nextTick();
    const store = useCloseGuardsStore();
    expect(store.reasonsFor("view:c1:x")).toHaveLength(1);
    reason.value = null;
    await nextTick();
    expect(store.reasonsFor("view:c1:x")).toHaveLength(0);
    reason.value = "Unsaved changes.";
    await nextTick();
    w.unmount();
    expect(store.reasonsFor("view:c1:x")).toHaveLength(0);
  });

  it("is inert outside a closable tab", async () => {
    reason.value = "Unsaved changes.";
    mountIn(null);
    await nextTick();
    expect(useCloseGuardsStore().reasons).toEqual({});
  });
});
