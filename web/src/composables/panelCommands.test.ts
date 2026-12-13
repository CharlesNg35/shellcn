import { describe, expect, it } from "vitest";
import { h, ref, type Component } from "vue";
import { mount } from "@vue/test-utils";
import { useKeymap } from "./useKeymap";
import { PanelCommand, usePanelCommand } from "./panelCommands";

// A pane that answers the location command and notes when it ran.
function pane(name: string, ran: string[]): Component {
  return {
    setup() {
      const el = ref<HTMLElement | null>(null);
      const cmd = usePanelCommand(el, PanelCommand.Location, () =>
        ran.push(name),
      );
      return () =>
        h("div", { ref: el, tabindex: 0, onFocusin: cmd.focused }, name);
    },
  };
}

function workspace(ran: string[], panes = ["left", "right"]): Component {
  return {
    setup() {
      useKeymap({
        palette: () => {},
        shortcuts: () => {},
        toggleSidebar: () => {},
      });
      return () =>
        h("div", [
          h(
            "button",
            {
              id: "tab",
              role: "tab",
              "aria-selected": "true",
              "aria-controls": "region",
            },
            "Files",
          ),
          h(
            "button",
            {
              id: "unselected",
              role: "tab",
              "aria-selected": "false",
              "aria-controls": "region",
            },
            "Logs",
          ),
          h("button", { id: "plain" }, "Other"),
          h(
            "div",
            { id: "region" },
            panes.map((p) => h(pane(p, ran))),
          ),
        ]);
    },
  };
}

function ctrlL(target: Element): KeyboardEvent {
  const event = new KeyboardEvent("keydown", {
    key: "l",
    ctrlKey: true,
    bubbles: true,
    cancelable: true,
  });
  target.dispatchEvent(event);
  return event;
}

describe("panel commands from a tab", () => {
  it("runs in the panel the focused tab shows, the last focused one first", () => {
    const ran: string[] = [];
    const w = mount(workspace(ran), { attachTo: document.body });
    const tab = w.get("#tab").element;

    expect(ctrlL(tab).defaultPrevented).toBe(true);
    expect(ran).toEqual(["left"]);

    w.findAll("[tabindex]")[1]!.element.dispatchEvent(
      new FocusEvent("focusin", { bubbles: true }),
    );
    ctrlL(tab);
    expect(ran).toEqual(["left", "right"]);
    w.unmount();
  });

  it("leaves Ctrl+L to the browser away from a tab, or when no panel answers", () => {
    const ran: string[] = [];
    const w = mount(workspace(ran), { attachTo: document.body });
    expect(ctrlL(w.get("#plain").element).defaultPrevented).toBe(false);
    w.unmount();

    const empty = mount(workspace(ran, []), { attachTo: document.body });
    expect(ctrlL(empty.get("#tab").element).defaultPrevented).toBe(false);
    empty.unmount();
    expect(ran).toEqual([]);
  });

  it("leaves the key to the browser on a focused tab that is not selected", () => {
    const ran: string[] = [];
    const w = mount(workspace(ran), { attachTo: document.body });
    expect(ctrlL(w.get("#unselected").element).defaultPrevented).toBe(false);
    expect(ran).toEqual([]);
    w.unmount();
  });
});
