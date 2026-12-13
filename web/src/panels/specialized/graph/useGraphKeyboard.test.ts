import { describe, expect, it, vi } from "vitest";
import { ref } from "vue";
import type { Node } from "@xyflow/vue";
import { useGraphKeyboard } from "./useGraphKeyboard";
import type { Box } from "./navigation";

const boxes: Box[] = [
  { id: "a", x: 0, y: 0, width: 100, height: 50 },
  { id: "b", x: 200, y: 0, width: 100, height: 50 },
];

function setup() {
  const frame = document.createElement("div");
  for (const b of boxes) {
    const el = frame.appendChild(document.createElement("div"));
    el.className = "vue-flow__node";
    el.dataset.id = b.id;
    el.tabIndex = -1;
  }
  document.body.appendChild(frame);
  const list: Node[] = boxes.map((b) => ({
    id: b.id,
    position: { x: b.x, y: b.y },
    data: {},
    domAttributes: { title: b.id },
  }));
  const nodes = ref<Node[]>([]);
  const updateNode = vi.fn();
  const open = vi.fn();
  const zoom = vi.fn();
  const keyboard = useGraphKeyboard({
    frame: ref(frame),
    nodes,
    boxes: () => boxes,
    updateNode,
    reveal: () => Promise.resolve(),
    open,
    zoom,
  });
  nodes.value = keyboard.withTabStop(list, "a");
  const press = (id: string | null, key: string) => {
    const target = id
      ? frame.querySelector<HTMLElement>(`[data-id="${id}"]`)!
      : frame;
    const event = new KeyboardEvent("keydown", {
      key,
      bubbles: true,
      cancelable: true,
    });
    Object.defineProperty(event, "target", { value: target });
    keyboard.onKeydown(event);
    return event;
  };
  return { frame, nodes, keyboard, updateNode, open, zoom, press };
}

describe("useGraphKeyboard", () => {
  it("gives the diagram a single tab stop that keeps other attributes", () => {
    const { nodes } = setup();
    expect(nodes.value.map((n) => n.domAttributes)).toEqual([
      { title: "a", tabIndex: 0 },
      { title: "b", tabIndex: -1 },
    ]);
  });

  it("moves focus and the tab stop to the nearest node in the arrow's direction", async () => {
    const { frame, updateNode, keyboard, press } = setup();
    const event = press("a", "ArrowRight");
    expect(event.defaultPrevented).toBe(true);
    await vi.waitFor(() =>
      expect(document.activeElement).toBe(frame.querySelector('[data-id="b"]')),
    );
    expect(keyboard.activeId.value).toBe("b");
    expect(updateNode).toHaveBeenCalledWith("a", {
      domAttributes: { title: "a", tabIndex: -1 },
    });
    expect(updateNode).toHaveBeenCalledWith("b", {
      domAttributes: { title: "b", tabIndex: 0 },
    });
  });

  it("swallows arrows at the edge so the node itself never moves", () => {
    const { keyboard, press } = setup();
    expect(press("a", "ArrowLeft").defaultPrevented).toBe(true);
    expect(keyboard.activeId.value).toBe("a");
  });

  it("opens a node on Enter and zooms on plus, minus and zero", () => {
    const { open, zoom, press } = setup();
    press("b", "Enter");
    expect(open).toHaveBeenCalledWith("b");
    press(null, "+");
    press(null, "-");
    press(null, "0");
    expect(zoom.mock.calls.flat()).toEqual(["in", "out", "fit"]);
  });

  it("leaves typing in a field alone", () => {
    const { frame, zoom, keyboard } = setup();
    const input = frame.appendChild(document.createElement("input"));
    const event = new KeyboardEvent("keydown", {
      key: "0",
      bubbles: true,
      cancelable: true,
    });
    Object.defineProperty(event, "target", { value: input });
    keyboard.onKeydown(event);
    expect(zoom).not.toHaveBeenCalled();
    expect(event.defaultPrevented).toBe(false);
  });
});
