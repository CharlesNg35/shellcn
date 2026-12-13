/* eslint-disable vue/one-component-per-file */
import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import { defineComponent, h, nextTick, ref } from "vue";
import { provideHeldState, reportHeldState } from "./heldState";

describe("held state", () => {
  it("tracks which views hold client state until they unmount", async () => {
    const holds = ref(false);
    const shown = ref(true);
    let host!: ReturnType<typeof provideHeldState>;
    const View = defineComponent({
      setup() {
        reportHeldState(
          () => "view:c1:v1",
          () => holds.value,
        );
        return () => h("p");
      },
    });
    mount(
      defineComponent({
        setup() {
          host = provideHeldState();
          return () => (shown.value ? h(View) : null);
        },
      }),
    );
    expect(host.holds("view:c1:v1")).toBe(false);
    holds.value = true;
    await nextTick();
    expect(host.holds("view:c1:v1")).toBe(true);
    shown.value = false;
    await nextTick();
    expect(host.holds("view:c1:v1")).toBe(false);
  });

  it("is a no-op without a host", () => {
    const View = defineComponent({
      setup() {
        reportHeldState(
          () => "view:c1:v1",
          () => true,
        );
        return () => h("p");
      },
    });
    expect(() => mount(View)).not.toThrow();
  });
});
