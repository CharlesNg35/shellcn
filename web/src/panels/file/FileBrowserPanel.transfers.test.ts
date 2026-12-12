import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { installFetch } from "@/test/fetchMock";
import { SlowXHR } from "@/test/slowXhr";
import type { FileBrowserConfig } from "@/types/projection";
import FileBrowserPanel from "./FileBrowserPanel.vue";
import FileToolbar from "./FileToolbar.vue";

function config(maxBytes = 100): FileBrowserConfig & Record<string, unknown> {
  return {
    pathParam: "path",
    routes: { read: "t.files.read" },
    upload: { routeId: "t.files.upload", fieldName: "files", maxBytes },
    writable: true,
  };
}

async function mountPanel(maxBytes?: number) {
  const calls = installFetch(() => ({
    body: { items: [], nextCursor: "", path: "/" },
  }));
  vi.stubGlobal("XMLHttpRequest", SlowXHR);
  const w = mount(FileBrowserPanel, {
    attachTo: document.body,
    props: {
      connectionId: "c1",
      source: { routeId: "t.files.list", params: { path: "/" } },
      config: config(maxBytes),
    },
  });
  await flushPromises();
  return { w, calls };
}

function sized(name: string, bytes: number): File {
  return new File(["x".repeat(bytes)], name);
}

async function drop(w: ReturnType<typeof mount>, files: File[]) {
  w.findComponent(FileToolbar).vm.$emit("upload", { files });
  await flushPromises();
}

beforeEach(() => {
  setActivePinia(createPinia());
  SlowXHR.reset();
});
afterEach(() => {
  document.body.innerHTML = "";
  vi.unstubAllGlobals();
});

describe("FileBrowserPanel transfers", () => {
  it("refuses a batch whose combined size exceeds the upload limit before sending", async () => {
    const { w } = await mountPanel(100);
    await drop(w, [sized("a.bin", 60), sized("b.bin", 60)]);

    expect(w.text()).toContain("add up to");
    expect(w.text()).toContain("smaller batches");
    expect(SlowXHR.instances).toHaveLength(0);
  });

  it("cancels a running upload from the toolbar", async () => {
    const { w } = await mountPanel();
    await drop(w, [sized("a.bin", 10)]);
    expect(SlowXHR.instances).toHaveLength(1);

    const cancel = w
      .findAll("button")
      .find((b) => b.text() === "Cancel upload");
    expect(cancel).toBeTruthy();
    await cancel!.trigger("click");
    await flushPromises();

    expect(SlowXHR.latest!.aborted).toBe(true);
    expect(w.findAll("button").some((b) => b.text() === "Cancel upload")).toBe(
      false,
    );
    expect(w.text()).not.toContain("Uploaded");
  });

  it("does not start a second upload while one is running", async () => {
    const { w } = await mountPanel();
    await drop(w, [sized("a.bin", 10)]);
    await drop(w, [sized("b.bin", 10)]);

    expect(SlowXHR.instances).toHaveLength(1);
    expect(w.text()).toContain("already running");
  });

  it("shows the server-side phase once every byte is sent", async () => {
    const { w } = await mountPanel();
    await drop(w, [sized("a.bin", 10)]);
    SlowXHR.latest!.finishSending();
    await flushPromises();

    expect(w.text()).toContain("finishing on the server");
    expect(w.findAll("button").some((b) => b.text() === "Cancel upload")).toBe(
      false,
    );
  });

  it("aborts an in-flight upload when the panel unmounts", async () => {
    const { w } = await mountPanel();
    await drop(w, [sized("a.bin", 10)]);
    w.unmount();
    expect(SlowXHR.latest!.aborted).toBe(true);
  });
});
