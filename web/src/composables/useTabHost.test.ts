/* eslint-disable vue/one-component-per-file */
import { afterEach, describe, expect, it } from "vitest";
import { defineComponent, h, ref } from "vue";
import { mount, type VueWrapper } from "@vue/test-utils";
import {
  activeTabHost,
  focusNextPane,
  useTabHost,
  type TabHost,
} from "./useTabHost";

const mounted: VueWrapper[] = [];

function pane(name: string): TabHost {
  const el = ref<HTMLElement | null>(null);
  const host: TabHost = {
    tabs: () => [name],
    active: () => name,
    activate: () => {},
    close: () => {},
    el: () => el.value,
  };
  const Pane = defineComponent({
    setup() {
      useTabHost(host);
      return () =>
        h("section", { ref: el, tabindex: -1, "data-pane": name }, [
          h("button", name),
        ]);
    },
  });
  mounted.push(mount(Pane, { attachTo: document.body }));
  return host;
}

afterEach(() => {
  mounted.splice(0).forEach((w) => w.unmount());
  document.body.innerHTML = "";
});

describe("tab hosts of a split", () => {
  it("act on the pane holding focus, else the last one shown", () => {
    const left = pane("left");
    const right = pane("right");
    expect(activeTabHost()).toBe(right);
    document.querySelector<HTMLElement>('[data-pane="left"] button')!.focus();
    expect(activeTabHost()).toBe(left);
  });

  it("move focus to the next pane and wrap around", () => {
    pane("left");
    pane("right");
    const panes = [...document.querySelectorAll<HTMLElement>("[data-pane]")];
    for (const p of panes) p.getClientRects = () => [{}] as never;
    document.querySelector<HTMLElement>('[data-pane="left"] button')!.focus();
    expect(focusNextPane()).toBe(true);
    expect(document.activeElement).toBe(panes[1]);
    focusNextPane();
    expect(document.activeElement).toBe(panes[0]);
  });

  it("skip a host whose pane is not on the page", () => {
    const shown = pane("shown");
    const el = ref<HTMLElement | null>(null);
    const Absent = defineComponent({
      setup() {
        useTabHost({
          tabs: () => [],
          active: () => undefined,
          activate: () => {},
          close: () => {},
          el: () => el.value,
        });
        return () => h("div");
      },
    });
    mounted.push(mount(Absent, { attachTo: document.body }));
    expect(activeTabHost()).toBe(shown);
  });

  it("leave focus alone without a split", () => {
    pane("only");
    expect(focusNextPane()).toBe(false);
  });
});
