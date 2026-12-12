import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h, nextTick, ref } from "vue";
import { enableAutoUnmount, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import {
  provideCloseScope,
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
    return () => h("div");
  },
});

function host(scope: string, show = true) {
  return defineComponent({
    setup() {
      provideCloseScope(() => scope);
      const confirmClose = useCloseConfirm();
      return { confirmClose };
    },
    render: () => (show ? h(Guarded) : h("div")),
  });
}

enableAutoUnmount(afterEach);

describe("close guards", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    require.mockReset();
    reason.value = null;
  });

  it("closes at once when nothing in the tab objects", () => {
    const w = mount(host("dock:c1:a"));
    const close = vi.fn();
    (
      w.vm as unknown as { confirmClose: (s: string, f: () => void) => void }
    ).confirmClose("dock:c1:a", close);
    expect(close).toHaveBeenCalled();
    expect(require).not.toHaveBeenCalled();
  });

  it("asks before closing a tab whose panel objects, and only then closes", async () => {
    const w = mount(host("dock:c1:a"));
    reason.value = "An open transaction is rolled back.";
    await nextTick();
    expect(useCloseGuardsStore().reasonsFor("dock:c1:a")).toEqual([
      "An open transaction is rolled back.",
    ]);
    const close = vi.fn();
    (
      w.vm as unknown as { confirmClose: (s: string, f: () => void) => void }
    ).confirmClose("dock:c1:a", close);
    expect(close).not.toHaveBeenCalled();
    expect(require).toHaveBeenCalledWith(
      expect.objectContaining({
        message: expect.stringContaining("open transaction"),
      }),
    );
    require.mock.calls[0][0].accept();
    expect(close).toHaveBeenCalled();
  });

  it("drops a panel's objection when it unmounts or no longer objects", async () => {
    reason.value = "Unsaved changes.";
    const w = mount(host("view:c1:x"));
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
    mount(Guarded);
    await nextTick();
    expect(useCloseGuardsStore().reasons).toEqual({});
  });
});
