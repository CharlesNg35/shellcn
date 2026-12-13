import { describe, expect, it, vi } from "vitest";
import { defineComponent, h, nextTick, ref } from "vue";
import { mount } from "@vue/test-utils";
import { fitCount, useActionFit } from "./actionFit";

describe("fitCount", () => {
  it("shows everything when it all fits", () => {
    expect(fitCount([80, 80, 80], 256, 40, 8)).toBe(3);
  });

  it("keeps room for the overflow button once something is left out", () => {
    expect(fitCount([80, 80, 80], 255, 40, 8)).toBe(2);
    expect(fitCount([80, 80, 80], 215, 40, 8)).toBe(1);
  });

  it("leaves only the overflow button when nothing else fits", () => {
    expect(fitCount([200, 80], 100, 40, 8)).toBe(0);
  });
});

describe("useActionFit", () => {
  it("remeasures when the actions change, not when the same keys are recomputed", async () => {
    const keys = ref(["a", "b"]);
    const root = ref<HTMLElement | null>(null);
    const host = mount(
      defineComponent({
        setup() {
          useActionFit(
            root,
            keys,
            () => true,
            () => false,
          );
          return () => h("div", { ref: root });
        },
      }),
    );
    await nextTick();
    const clientWidth = vi.spyOn(root.value!, "clientWidth", "get");
    clientWidth.mockReturnValue(300);

    keys.value = ["a", "b"];
    await nextTick();
    await nextTick();
    expect(clientWidth).not.toHaveBeenCalled();

    keys.value = ["a", "b", "c"];
    await nextTick();
    await nextTick();
    expect(clientWidth).toHaveBeenCalled();
    host.unmount();
  });
});
