import { ref, type Ref } from "vue";
import type { Node } from "@xyflow/vue";
import {
  ARROW_DIRECTIONS,
  nearestInDirection,
  bestOnScreen,
  partlyOnScreen,
  type Box,
  type Screen,
} from "./navigation";

export type ZoomStep = "in" | "out" | "first" | "fit";

interface GraphKeyboardOptions {
  frame: Ref<HTMLElement | null>;
  nodes: Readonly<Ref<readonly Node[]>>;
  boxes: () => Box[];
  updateNode: (id: string, update: Partial<Node>) => void;
  // Brings an off-screen node into view: only on-screen nodes are mounted.
  reveal: (box: Box) => Promise<void>;
  open: (id: string) => void | Promise<void>;
  // Closes what Enter opened; false when nothing was open.
  dismiss: () => boolean;
  // `around` is the focused node, which a zoom keeps in place on screen.
  zoom: (step: ZoomStep, around: string | null) => void;
}

const ZOOM_KEYS: Record<string, ZoomStep> = {
  "+": "in",
  "=": "in",
  "-": "out",
  "0": "first",
};

function zoomKey(event: KeyboardEvent): ZoomStep | undefined {
  if (event.code === "Digit0" && event.shiftKey) return "fit";
  return ZOOM_KEYS[event.key];
}

function focusLost(): boolean {
  const el = document.activeElement;
  return !el || el === document.body || !el.isConnected;
}

// One tab stop for the whole diagram (roving tabindex): Tab enters on the
// active node, arrows move between nodes, Tab leaves.
export function useGraphKeyboard(o: GraphKeyboardOptions) {
  const activeId = ref<string | null>(null);
  // Whether the keyboard user is working in the diagram: a node they were on
  // can unmount when it leaves the viewport, which drops focus to <body>.
  let engaged = false;

  // Vue Flow spreads domAttributes over its own `tabIndex`, so the key must
  // match that spelling (the typed `tabindex` would leave both in place).
  function tabStop(node: Node, active: boolean): Node["domAttributes"] {
    return {
      ...node.domAttributes,
      tabIndex: active ? 0 : -1,
    } as Node["domAttributes"];
  }

  function withTabStop<T extends Node>(list: T[], fallback?: string): T[] {
    if (!list.some((n) => n.id === activeId.value)) {
      activeId.value = fallback ?? list[0]?.id ?? null;
    }
    return list.map((n) => ({
      ...n,
      domAttributes: tabStop(n, n.id === activeId.value),
    }));
  }

  function setActive(id: string): void {
    const previous = activeId.value;
    if (previous === id) return;
    activeId.value = id;
    for (const node of o.nodes.value) {
      if (node.id === previous || node.id === id) {
        o.updateNode(node.id, { domAttributes: tabStop(node, node.id === id) });
      }
    }
  }

  async function focus(id: string): Promise<void> {
    setActive(id);
    const box = o.boxes().find((b) => b.id === id);
    if (box) await o.reveal(box);
    const selector = `.vue-flow__node[data-id="${CSS.escape(id)}"]`;
    for (let i = 0; i < 30; i++) {
      const el = o.frame.value?.querySelector<HTMLElement>(selector);
      if (el) {
        el.focus({ preventScroll: true });
        return;
      }
      await new Promise((r) => requestAnimationFrame(r));
    }
  }

  function onFocusIn(event: FocusEvent): void {
    const id = (event.target as HTMLElement | null)
      ?.closest(".vue-flow__node")
      ?.getAttribute("data-id");
    engaged = Boolean(id);
    if (id) setActive(id);
  }

  function onFocusOut(event: FocusEvent): void {
    const next = event.relatedTarget;
    if (next instanceof Element && !o.frame.value?.contains(next))
      engaged = false;
  }

  function onPointerDown(): void {
    engaged = false;
  }

  // The active node left the viewport: the tab stop moves to the node best
  // placed on screen, and so does focus when it was lost with the node.
  function handOff(screen: Screen): void {
    const boxes = o.boxes();
    const current = boxes.find((b) => b.id === activeId.value);
    if (!current || partlyOnScreen(current, screen)) return;
    const next = bestOnScreen(boxes, screen);
    if (!next) return;
    if (engaged && focusLost()) void focus(next);
    else setActive(next);
  }

  // Focus returns to the active node after something it opened closes.
  function restoreFocus(): void {
    if (activeId.value && focusLost()) void focus(activeId.value);
  }

  function onKeydown(event: KeyboardEvent): void {
    if (event.altKey || event.ctrlKey || event.metaKey) return;
    const target = event.target as HTMLElement;
    if (target.closest("input, textarea, select, [contenteditable]")) return;
    const id =
      target.closest(".vue-flow__node")?.getAttribute("data-id") ?? null;
    const direction = ARROW_DIRECTIONS[event.key];
    if (direction) {
      if (!id) return;
      const boxes = o.boxes();
      const from = boxes.find((b) => b.id === id);
      const next = from && nearestInDirection(from, boxes, direction);
      if (next) void focus(next);
    } else if (event.key === "Enter") {
      if (!id) return;
      void o.open(id);
    } else if (event.key === "Escape") {
      if (!o.dismiss()) return;
    } else if (zoomKey(event)) {
      o.zoom(zoomKey(event)!, id);
    } else {
      return;
    }
    // Ahead of Vue Flow's own handler, which moves the node on arrows.
    event.preventDefault();
    event.stopPropagation();
  }

  return {
    activeId,
    withTabStop,
    setActive,
    focus,
    handOff,
    restoreFocus,
    onKeydown,
    onFocusIn,
    onFocusOut,
    onPointerDown,
  };
}
