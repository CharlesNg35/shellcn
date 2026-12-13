import { afterEach, describe, expect, it } from "vitest";
import { defineComponent, h, nextTick, useTemplateRef } from "vue";
import { mount } from "@vue/test-utils";
import { useToastClearance, useToastLift } from "./useToastClearance";

function rect(top: number, left: number, right: number): DOMRect {
  const height = 900 - top;
  return {
    top,
    left,
    right,
    bottom: 900,
    height,
    width: right - left,
    x: left,
    y: top,
    toJSON: () => ({}),
  };
}

function region(box: DOMRect) {
  return defineComponent({
    setup() {
      const el = useTemplateRef<HTMLElement>("el");
      useToastClearance(el);
      return () =>
        h("div", {
          ref: "el",
          onVnodeMounted: (v) => {
            (v.el as HTMLElement).getBoundingClientRect = () => box;
          },
        });
    },
  });
}

const Toaster = defineComponent({
  setup() {
    const lift = useToastLift(372);
    return () => h("output", String(lift.value));
  },
});

Object.assign(window, { innerWidth: 1280, innerHeight: 900 });

afterEach(() => {
  document.body.innerHTML = "";
});

async function settle(): Promise<void> {
  window.dispatchEvent(new Event("resize"));
  await nextTick();
  await nextTick();
}

describe("toast clearance", () => {
  it("lifts the toaster above a region docked under it and drops it when the region goes", async () => {
    const toaster = mount(Toaster, { attachTo: document.body });
    const tray = mount(region(rect(700, 260, 1280)), {
      attachTo: document.body,
    });
    await settle();
    expect(toaster.text()).toBe("200");

    tray.unmount();
    await nextTick();
    expect(toaster.text()).toBe("0");
  });

  it("ignores a region that does not reach the toaster's column", async () => {
    const toaster = mount(Toaster, { attachTo: document.body });
    mount(region(rect(700, 0, 600)), { attachTo: document.body });
    await settle();
    expect(toaster.text()).toBe("0");
  });
});
