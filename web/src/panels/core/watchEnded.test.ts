/* eslint-disable vue/one-component-per-file -- a host and the panel it encloses. */
import { beforeEach, describe, expect, it } from "vitest";
import { defineComponent, h, nextTick, ref } from "vue";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { provideCloseScope } from "./closeGuard";
import { useReportWatchEnded } from "./watchEnded";
import { useEndedWatchesStore } from "@/stores/endedWatches";

beforeEach(() => setActivePinia(createPinia()));

const reason = ref<string | null>(null);

const Watcher = defineComponent({
  setup() {
    useReportWatchEnded(() => reason.value);
    return () => h("div");
  },
});

function hostOf(scope: string | null) {
  return defineComponent({
    setup() {
      provideCloseScope(() => scope);
      return () => h(Watcher);
    },
  });
}

describe("useReportWatchEnded", () => {
  it("marks its host while the watch has ended and forgets it on unmount", async () => {
    reason.value = null;
    const store = useEndedWatchesStore();
    const w = mount(hostOf("view:c1:a"));
    expect(store.isEnded("view:c1:a")).toBe(false);

    reason.value = "Live updates stopped.";
    await nextTick();
    expect(store.isEnded("view:c1:a")).toBe(true);

    reason.value = null;
    await nextTick();
    expect(store.isEnded("view:c1:a")).toBe(false);

    reason.value = "Live updates stopped.";
    await nextTick();
    w.unmount();
    expect(store.isEnded("view:c1:a")).toBe(false);
  });

  it("does nothing outside a closable host", () => {
    reason.value = "Live updates stopped.";
    mount(Watcher);
    expect(Object.keys(useEndedWatchesStore().ended)).toHaveLength(0);
  });
});
