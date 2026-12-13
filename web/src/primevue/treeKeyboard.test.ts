import { afterEach, describe, expect, it } from "vitest";
import { defineComponent, h, nextTick, ref } from "vue";
import { flushPromises, mount } from "@vue/test-utils";
import PrimeVue from "primevue/config";
import Tree from "primevue/tree";
import type { TreeNode } from "primevue/treenode";
import { primeVuePassthrough } from "./preset";

function item(label: string): HTMLElement {
  return [...document.querySelectorAll<HTMLElement>('[role="treeitem"]')].find(
    (li) =>
      li.querySelector('[data-pc-section="nodelabel"]')?.textContent?.trim() ===
      label,
  )!;
}

function press(el: HTMLElement, key: string): void {
  el.dispatchEvent(
    new KeyboardEvent("keydown", { key, code: key, bubbles: true }),
  );
}

function mountTree(nodes: TreeNode[], initiallyExpanded: string[] = []) {
  const expandedKeys = ref<Record<string, boolean>>(
    Object.fromEntries(initiallyExpanded.map((k) => [k, true])),
  );
  const expanded: string[] = [];
  const Host = defineComponent({
    setup() {
      return () =>
        h(Tree, {
          value: nodes,
          expandedKeys: expandedKeys.value,
          "onUpdate:expandedKeys": (v: Record<string, boolean>) =>
            (expandedKeys.value = v),
          onNodeExpand: (n: TreeNode) => expanded.push(String(n.key)),
        });
    },
  });
  const w = mount(Host, {
    attachTo: document.body,
    global: {
      plugins: [[PrimeVue, { unstyled: true, pt: primeVuePassthrough }]],
    },
  });
  return { w, expanded, expandedKeys };
}

describe("tree keyboard", () => {
  afterEach(() => {
    document.body.innerHTML = "";
  });

  it("opens a collapsed lazy node in place instead of jumping to its sibling", async () => {
    const { w, expanded } = mountTree([
      { key: "a", label: "Alpha", leaf: false },
      { key: "b", label: "Beta", leaf: false },
    ]);
    const alpha = item("Alpha");
    alpha.focus();

    press(alpha, "ArrowRight");
    await flushPromises();

    expect(expanded).toEqual(["a"]);
    expect(document.activeElement).toBe(item("Alpha"));
    expect(item("Alpha").getAttribute("aria-expanded")).toBe("true");
    w.unmount();
  });

  it("steps into the first child of an open node", async () => {
    const { w } = mountTree(
      [
        {
          key: "a",
          label: "Alpha",
          children: [{ key: "a1", label: "Alpha one" }],
        },
        { key: "b", label: "Beta" },
      ],
      ["a"],
    );
    const alpha = item("Alpha");
    alpha.focus();

    press(alpha, "ArrowRight");
    await nextTick();

    expect(document.activeElement).toBe(item("Alpha one"));
    expect(item("Alpha one").tabIndex).toBe(0);
    expect(alpha.tabIndex).toBe(-1);
    w.unmount();
  });

  it("does nothing on a leaf", async () => {
    const { w, expanded } = mountTree([
      { key: "a", label: "Alpha" },
      { key: "b", label: "Beta" },
    ]);
    const alpha = item("Alpha");
    alpha.focus();

    press(alpha, "ArrowRight");
    await nextTick();

    expect(expanded).toEqual([]);
    expect(document.activeElement).toBe(alpha);
    w.unmount();
  });

  it("still moves with the other arrows", async () => {
    const { w } = mountTree([
      { key: "a", label: "Alpha" },
      { key: "b", label: "Beta" },
    ]);
    const alpha = item("Alpha");
    alpha.focus();

    press(alpha, "ArrowDown");
    await nextTick();

    expect(document.activeElement).toBe(item("Beta"));
    w.unmount();
  });
});
