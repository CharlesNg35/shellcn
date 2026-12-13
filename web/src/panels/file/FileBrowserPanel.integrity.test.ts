import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { installFetch, type MockHandler } from "@/test/fetchMock";
import type { FileBrowserConfig, FileEntry } from "@/types/projection";
import FileBrowserPanel from "./FileBrowserPanel.vue";
import { mockEditors } from "./testing/codemirrorMock";

vi.mock("../../codemirror", async () =>
  (await import("./testing/codemirrorMock")).codemirrorMockModule(),
);

const bigLog: FileEntry = {
  name: "big.log",
  path: "/big.log",
  isDir: false,
  size: 50 * 1024 * 1024,
  mime: "text/plain",
};

function config(): FileBrowserConfig & Record<string, unknown> {
  return {
    pathParam: "path",
    routes: {
      read: "t.files.read",
      download: "t.files.download",
      write: "t.files.write",
      delete: "t.files.delete",
    },
    writable: true,
  };
}

function mountPanel(handler: MockHandler) {
  const calls = installFetch(handler);
  const w = mount(FileBrowserPanel, {
    attachTo: document.body,
    props: {
      connectionId: "c1",
      source: { routeId: "t.files.list", params: { path: "/" } },
      config: config(),
    },
  });
  return { w, calls };
}

async function openFile(w: ReturnType<typeof mount>, name: string) {
  await w
    .findAll('[role="row"][data-row]')
    .find((b) => b.text().includes(name))!
    .trigger("click");
  await flushPromises();
}

beforeEach(() => {
  localStorage.setItem("shellcn.files.preview", "true");
  setActivePinia(createPinia());
  mockEditors.length = 0;
});
afterEach(() => {
  document.body.innerHTML = "";
  vi.unstubAllGlobals();
});
// A panel left mounted keeps reacting to shared localStorage keys: when a
// later test opens the second pane, every earlier panel opens one too.
// Registered after the hook above because after-hooks run in reverse, so
// panels unmount while their DOM is still attached.
enableAutoUnmount(afterEach);

describe("FileBrowserPanel data integrity", () => {
  it("never offers to save a truncated preview and points to the full file", async () => {
    const { w, calls } = mountPanel((url) => {
      if (url.includes("t.files.list"))
        return { body: { items: [bigLog], nextCursor: "", path: "/" } };
      if (url.includes("t.files.read"))
        return {
          body: {
            path: "/big.log",
            mime: "text/plain",
            encoding: "utf8",
            content: "first megabyte…",
            size: bigLog.size,
            truncated: true,
          },
        };
      return { body: {} };
    });
    await flushPromises();
    await openFile(w, "big.log");

    await vi.waitFor(() => expect(mockEditors.length).toBeGreaterThan(0));
    expect(mockEditors.at(-1)!.readOnly).toBe(true);
    expect(w.findAll("button").some((b) => b.text() === "Save")).toBe(false);
    expect(w.text()).toContain("too large to edit inline");
    expect(w.text()).toContain("50.0 MiB");
    const download = w.find('a[download="big.log"]');
    expect(download.exists()).toBe(true);
    expect(
      calls.mock.calls.some(([u]) => String(u).includes("files.write")),
    ).toBe(false);
  });
});
