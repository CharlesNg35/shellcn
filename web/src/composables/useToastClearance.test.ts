import { afterEach, describe, expect, it } from "vitest";
import {
  defineComponent,
  effectScope,
  h,
  nextTick,
  useTemplateRef,
  type PropType,
} from "vue";
import { mount } from "@vue/test-utils";
import { useToastClearance, useToastLift } from "./useToastClearance";

function rect(top: number, left: number, right: number): DOMRect {
  return {
    top,
    left,
    right,
    bottom: 900,
    height: 900 - top,
    width: right - left,
    x: left,
    y: top,
    toJSON: () => ({}),
  };
}

const Region = defineComponent({
  props: {
    box: { type: Object as PropType<DOMRect>, required: true },
    band: { type: Number, default: undefined },
  },
  setup(props) {
    useToastClearance(useTemplateRef<HTMLElement>("el"), {
      band: () => props.band,
    });
    return () =>
      h("div", {
        ref: "el",
        onVnodeMounted: (v) => {
          (v.el as HTMLElement).getBoundingClientRect = () => props.box;
        },
      });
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
    const scope = effectScope();
    const lift = scope.run(() => useToastLift(372))!;
    const tray = mount(Region, {
      props: { box: rect(700, 260, 1280) },
      attachTo: document.body,
    });
    await settle();
    expect(lift.value).toBe(200);

    tray.unmount();
    await nextTick();
    expect(lift.value).toBe(0);
    scope.stop();
  });

  it("ignores a region that does not reach the toaster's column", async () => {
    const scope = effectScope();
    const lift = scope.run(() => useToastLift(372))!;
    mount(Region, {
      props: { box: rect(700, 0, 600) },
      attachTo: document.body,
    });
    await settle();
    expect(lift.value).toBe(0);
    scope.stop();
  });

  it("clears only the bottom band of a tall content area", async () => {
    const scope = effectScope();
    const lift = scope.run(() => useToastLift(372))!;
    mount(Region, {
      props: { box: rect(0, 260, 1280), band: 48 },
      attachTo: document.body,
    });
    await settle();
    expect(lift.value).toBe(48);
    scope.stop();
  });

  it("follows a band that changes, such as a footer growing with zoom", async () => {
    const scope = effectScope();
    const lift = scope.run(() => useToastLift(372))!;
    const region = mount(Region, {
      props: { box: rect(0, 260, 1280), band: 48 },
      attachTo: document.body,
    });
    await settle();
    expect(lift.value).toBe(48);
    await region.setProps({ band: 96 });
    expect(lift.value).toBe(96);
    scope.stop();
  });
});
