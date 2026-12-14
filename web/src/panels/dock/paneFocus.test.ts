import { afterEach, describe, expect, it, vi } from "vitest";
import { nextTick } from "vue";
import { focusAfterMove } from "./paneFocus";

async function settle(): Promise<void> {
  await nextTick();
  vi.runAllTimers();
}

function page(side: boolean): void {
  document.body.innerHTML = `
    <div data-test="workspace-tabs-pane" data-connection="c1" tabindex="-1">
      <button role="tab" aria-selected="false">Terminal</button>
      <button role="tab" aria-selected="true" id="files">Files</button>
    </div>
    ${
      side
        ? `<section data-test="dock-side" tabindex="-1">
            <div data-test="dock-tab-tab:files"><button id="side-files">Files</button></div>
            <div data-test="dock-tab-logs"><button id="side-logs" aria-current="true">Logs</button></div>
            <div data-dock-pane="side" data-connection="c1"></div>
          </section>`
        : ""
    }`;
}

describe("focusAfterMove", () => {
  afterEach(() => {
    vi.useRealTimers();
    document.body.innerHTML = "";
  });

  it("focuses the moved item's tab in its new pane", async () => {
    vi.useFakeTimers();
    page(true);
    focusAfterMove("c1", "side", "tab:files");
    await settle();
    expect(document.activeElement?.id).toBe("side-files");
  });

  it("falls back to the pane's current tab", async () => {
    vi.useFakeTimers();
    page(true);
    focusAfterMove("c1", "side");
    await settle();
    expect(document.activeElement?.id).toBe("side-logs");
  });

  it("focuses the workspace's selected tab when a tab returns", async () => {
    vi.useFakeTimers();
    page(false);
    focusAfterMove("c1", "workspace");
    await settle();
    expect(document.activeElement?.id).toBe("files");
  });

  it("lands on the workspace when the pane it targets has closed", async () => {
    vi.useFakeTimers();
    page(false);
    focusAfterMove("c1", "side", "logs");
    await settle();
    expect(document.activeElement?.id).toBe("files");
  });
});
