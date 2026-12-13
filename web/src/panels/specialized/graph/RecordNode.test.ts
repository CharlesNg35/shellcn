import { mount } from "@vue/test-utils";
import { describe, expect, it } from "vitest";
import source from "./RecordNode.vue?raw";
import RecordNode from "./RecordNode.vue";
import {
  RECORD_BORDER,
  nodeSize,
  recordHandles,
  type RecordNodeData,
} from "./model";
import type { GraphNode } from "./types";

// Where Vue Flow would measure each drawn anchor, from what RecordNode renders:
// handles sit on the padding box (inside the record border), left ones are
// shifted back by half their size and right ones forward (xyflow's
// translate(∓50%)), and anchors without a row offset sit at mid height.
function drawnAnchors(
  data: RecordNodeData,
  box: { width: number; height: number },
) {
  const wrapper = mount(RecordNode, {
    props: { id: "orders", data },
    global: { stubs: { AppIcon: true } },
  });
  const anchors = wrapper.findAll(".vue-flow__handle").map((h) => {
    const el = h.element as HTMLElement;
    const side = parseFloat(el.style.width);
    expect(parseFloat(el.style.height)).toBe(side);
    const right = el.classList.contains("vue-flow__handle-right");
    const top = el.style.top
      ? RECORD_BORDER + parseFloat(el.style.top)
      : box.height / 2;
    return {
      id: el.dataset.handleid ?? null,
      type: el.classList.contains("source") ? "source" : "target",
      position: right ? "right" : "left",
      x: (right ? box.width - RECORD_BORDER : RECORD_BORDER) - side / 2,
      y: top - side / 2,
      width: side,
      height: side,
    };
  });
  wrapper.unmount();
  return anchors;
}

describe("RecordNode anchors", () => {
  it("draws its anchors exactly where recordHandles declares them", () => {
    const node: GraphNode = {
      id: "orders",
      fields: Array.from({ length: 25 }, (_, i) => ({ name: `f${i}` })),
    };
    const data: RecordNodeData = {
      label: "orders",
      fields: node.fields!,
      inFields: ["f0", "f7"],
      outFields: ["f3", "f19"],
    };
    const size = nodeSize(node);
    const box = { width: size.width, height: size.height + 2 * RECORD_BORDER };
    expect(drawnAnchors(data, box)).toEqual(recordHandles(data, box));
  });

  it("keeps the record border the declared geometry assumes", () => {
    const rule = source.match(/\n\.record-node \{([^}]*)\}/)?.[1] ?? "";
    expect(rule).toMatch(new RegExp(`border: ${RECORD_BORDER}px solid`));
    expect(rule).toMatch(/width: 240px/);
  });
});
