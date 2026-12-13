import { describe, expect, it } from "vitest";
import {
  defineComponent,
  effectScope,
  h,
  nextTick,
  ref,
  useTemplateRef,
  type PropType,
} from "vue";
import { mount } from "@vue/test-utils";
import {
  TOASTER_TOP,
  useToastClearance,
  useToastLift,
  useToastPlacement,
} from "./useToastClearance";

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

  it("flips the toaster to the top when its stack no longer fits above a tall dock", async () => {
    const scope = effectScope();
    const stack = ref(64);
    const placement = scope.run(() => useToastPlacement(372, stack, 16))!;
    const dock = mount(Region, {
      props: { box: rect(200, 260, 1280) },
      attachTo: document.body,
    });
    await settle();
    expect(placement.flipped.value).toBe(false);
    expect(placement.lift.value).toBe(700);

    stack.value = 3 * 64 + 2 * 14;
    expect(placement.flipped.value).toBe(true);
    expect(placement.lift.value).toBe(0);

    await dock.setProps({ box: rect(900 - 400, 260, 1280) });
    await settle();
    expect(16 + 400 + stack.value).toBeLessThanOrEqual(900 - TOASTER_TOP);
    expect(placement.flipped.value).toBe(false);
    expect(placement.lift.value).toBe(400);
    dock.unmount();
    scope.stop();
  });
});
