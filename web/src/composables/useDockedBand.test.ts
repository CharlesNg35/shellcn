import { describe, expect, it, vi } from "vitest";
import {
  defineComponent,
  h,
  nextTick,
  useTemplateRef,
  type PropType,
} from "vue";
import { mount } from "@vue/test-utils";
import { BOTTOM_DOCK_ATTR, useDockedBand } from "./useDockedBand";

interface Box {
  top: number;
  bottom: number;
}

function rect({ top, bottom }: Box): DOMRect {
  return {
    top,
    bottom,
    left: 0,
    right: 1280,
    height: bottom - top,
    width: 1280,
    x: 0,
    y: top,
    toJSON: () => ({}),
  };
}

function boxed(box: Box) {
  return (v: { el: unknown }) => {
    (v.el as HTMLElement).getBoundingClientRect = () => rect(box);
  };
}

const Shell = defineComponent({
  props: {
    docks: { type: Array as PropType<Box[]>, default: () => [] },
  },
  setup(props, { expose }) {
    const band = useDockedBand(useTemplateRef<HTMLElement>("content"), 48);
    expose({ band });
    return () =>
      h(
        "main",
        { ref: "content", onVnodeMounted: boxed({ top: 60, bottom: 900 }) },
        props.docks.map((box, i) =>
          h("div", {
            key: i,
            [BOTTOM_DOCK_ATTR]: "",
            onVnodeMounted: boxed(box),
          }),
        ),
      );
  },
});

function bandOf(wrapper: ReturnType<typeof mount>): number {
  return (wrapper.vm as unknown as { band: number }).band;
}

describe("docked band", () => {
  it("falls back when the open panel docks nothing at its bottom", async () => {
    const shell = mount(Shell, { attachTo: document.body });
    await nextTick();
    expect(bandOf(shell)).toBe(48);
  });

  it("grows to the tallest control docked at the bottom, as at high zoom", async () => {
    const shell = mount(Shell, {
      props: {
        docks: [
          { top: 870, bottom: 900 },
          { top: 804, bottom: 896 },
        ],
      },
      attachTo: document.body,
    });
    await nextTick();
    expect(bandOf(shell)).toBe(96);
  });

  it("never shrinks below the fallback for a short footer", async () => {
    const shell = mount(Shell, {
      props: { docks: [{ top: 870, bottom: 900 }] },
      attachTo: document.body,
    });
    await nextTick();
    expect(bandOf(shell)).toBe(48);
  });

  it("ignores hidden docks and docks well above the bottom edge", async () => {
    const shell = mount(Shell, {
      props: {
        docks: [
          { top: 700, bottom: 700 },
          { top: 300, bottom: 400 },
        ],
      },
      attachTo: document.body,
    });
    await nextTick();
    expect(bandOf(shell)).toBe(48);
  });

  it("picks up a dock the panel renders later and lets go when it leaves", async () => {
    const shell = mount(Shell, { attachTo: document.body });
    await nextTick();
    await shell.setProps({ docks: [{ top: 780, bottom: 900 }] });
    await vi.waitFor(() => expect(bandOf(shell)).toBe(120));
    await shell.setProps({ docks: [] });
    await vi.waitFor(() => expect(bandOf(shell)).toBe(48));
  });

  it("does not rescan for children that hold no dock, such as grid rows", async () => {
    const shell = mount(Shell, { attachTo: document.body });
    await nextTick();
    const root = shell.element as HTMLElement;
    const scan = vi.spyOn(root, "querySelectorAll");
    for (let i = 0; i < 5; i++) root.appendChild(document.createElement("tr"));
    await new Promise((r) => setTimeout(r, 50));
    expect(scan).not.toHaveBeenCalled();
  });
});
