/* eslint-disable vue/one-component-per-file */
import { describe, expect, it } from "vitest";
import { defineComponent, h, nextTick, ref } from "vue";
import { mount } from "@vue/test-utils";
import ConfirmationEventBus from "primevue/confirmationeventbus";
import type { ConfirmationOptions } from "primevue/confirmationoptions";
import { provideViewDirty, useViewDirty } from "./viewDirty";

describe("view dirty registry", () => {
  it("guards only the view whose form is dirty, and forgets unmounted views", async () => {
    const active = ref("a");
    const show = ref(true);
    let guard!: ReturnType<typeof provideViewDirty>;
    const View = defineComponent({
      props: { dirty: { type: Boolean, default: false } },
      setup(props) {
        useViewDirty(() => props.dirty);
        return () => h("div");
      },
    });
    const Host = defineComponent({
      setup() {
        guard = provideViewDirty(() => active.value);
        return () => (show.value ? h(View, { dirty: true }) : null);
      },
    });
    mount(Host);

    const asked: ConfirmationOptions[] = [];
    const onConfirm = (o: ConfirmationOptions) => void asked.push(o);
    ConfirmationEventBus.on("confirm", onConfirm);

    let closed = 0;
    expect(await guard.closeGuarded("b", () => void closed++)).toBe(true);
    expect(asked).toHaveLength(0);

    const pending = guard.closeGuarded("a", () => void closed++);
    expect(asked).toHaveLength(1);
    asked[0].reject?.();
    expect(await pending).toBe(false);
    expect(closed).toBe(1);

    show.value = false;
    await nextTick();
    expect(await guard.closeGuarded("a", () => void closed++)).toBe(true);
    expect(asked).toHaveLength(1);
    expect(closed).toBe(2);
    ConfirmationEventBus.off("confirm", onConfirm);
  });
});
