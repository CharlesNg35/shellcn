import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { installFetch } from "@/test/fetchMock";
import { SlowXHR } from "@/test/slowXhr";
import type { FileBrowserConfig } from "@/types/projection";
import FileBrowserPanel from "./FileBrowserPanel.vue";
import FileBrowserPane from "./FileBrowserPane.vue";
import FileToolbar from "./FileToolbar.vue";
import { MAX_CONCURRENT_TRANSFERS } from "./transfers/useTransferStore";

function config(maxBytes = 100): FileBrowserConfig & Record<string, unknown> {
  return {
    pathParam: "path",
    routes: { read: "t.files.read", mkdir: "t.files.mkdir" },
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

async function pick(w: ReturnType<typeof mount>, files: File[]) {
  w.findComponent(FileToolbar).vm.$emit("upload", { files });
  await flushPromises();
}

function button(w: ReturnType<typeof mount>, label: string) {
  return w.find(`button[aria-label="${label}"]`);
}

beforeEach(() => {
  localStorage.setItem("shellcn.files.preview", "true");
  setActivePinia(createPinia());
  SlowXHR.reset();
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

describe("FileBrowserPanel transfers", () => {
  it("uploads each file on its own and lists it with progress", async () => {
    const { w } = await mountPanel();
    await pick(w, [sized("a.bin", 10), sized("b.bin", 10)]);

    expect(SlowXHR.instances).toHaveLength(2);
    const transfers = w.get('[aria-label="Transfers"]');
    expect(transfers.text()).toContain("a.bin");
    expect(transfers.text()).toContain("b.bin");
    expect(transfers.text()).toContain("2 in progress");
    expect(transfers.findAll('[role="progressbar"]')).toHaveLength(2);
  });

  it("runs a limited number of transfers at once and queues the rest", async () => {
    const { w } = await mountPanel();
    const files = Array.from({ length: MAX_CONCURRENT_TRANSFERS + 2 }, (_, i) =>
      sized(`f${i}.bin`, 5),
    );
    await pick(w, files);

    expect(SlowXHR.instances).toHaveLength(MAX_CONCURRENT_TRANSFERS);
    expect(w.text()).toContain("2 waiting");

    SlowXHR.instances[0]!.respond(200);
    await flushPromises();
    expect(SlowXHR.instances).toHaveLength(MAX_CONCURRENT_TRANSFERS + 1);
  });

  it("cancels one upload and retries it", async () => {
    const { w } = await mountPanel();
    await pick(w, [sized("a.bin", 10)]);
    await button(w, "Cancel upload of a.bin").trigger("click");
    await flushPromises();

    expect(SlowXHR.latest!.aborted).toBe(true);
    expect(w.text()).toContain("Cancelled");

    await button(w, "Retry upload of a.bin").trigger("click");
    await flushPromises();
    expect(SlowXHR.instances).toHaveLength(2);
    expect(SlowXHR.latest!.aborted).toBe(false);
  });

  it("marks a failed upload and offers a retry", async () => {
    const { w } = await mountPanel();
    await pick(w, [sized("a.bin", 10)]);
    SlowXHR.latest!.respond(500, { error: "disk full" });
    await flushPromises();

    expect(w.text()).toContain("disk full");
    expect(button(w, "Retry upload of a.bin").exists()).toBe(true);
  });

  it("refuses only the files over the size limit", async () => {
    const { w } = await mountPanel(100);
    await pick(w, [sized("big.bin", 200), sized("ok.bin", 10)]);

    expect(w.text()).toContain("big.bin is 200 B");
    expect(SlowXHR.instances).toHaveLength(1);
    expect(w.get('[aria-label="Transfers"]').text()).toContain("ok.bin");
  });

  it("shows the server-side phase once every byte is sent", async () => {
    const { w } = await mountPanel();
    await pick(w, [sized("a.bin", 10)]);
    SlowXHR.latest!.finishSending();
    await flushPromises();

    expect(w.text()).toContain("Finishing on the server");
    expect(button(w, "Cancel upload of a.bin").exists()).toBe(false);
  });

  it("keeps uploading after the panel is closed", async () => {
    const { w } = await mountPanel();
    await pick(w, [sized("a.bin", 10)]);
    w.unmount();
    expect(SlowXHR.latest!.aborted).toBe(false);
  });

  it("creates the folders of a picked folder before its files", async () => {
    const { w, calls } = await mountPanel();
    const file = sized("a.txt", 3);
    Object.defineProperty(file, "webkitRelativePath", {
      value: "photos/2024/a.txt",
    });
    const panel = w.findComponent(FileBrowserPane).vm as unknown as {
      $: {
        setupState: { transfers: { uploadPickedFolder: (f: File[]) => void } };
      };
    };
    panel.$.setupState.transfers.uploadPickedFolder([file]);
    await flushPromises();

    const mkdirs = calls.mock.calls
      .map(([input, init]) => [String(input), init] as const)
      .filter(([url]) => url.includes("t.files.mkdir"))
      .map(([url, init]) => [
        new URL(url, "http://x").searchParams.get("p.path"),
        JSON.parse(String(init?.body)).name,
      ]);
    expect(mkdirs).toEqual([
      ["/", "photos"],
      ["/photos", "2024"],
    ]);
    expect(SlowXHR.latest!.url).toContain("p.path=%2Fphotos%2F2024");
    expect(w.text()).toContain("photos/2024/a.txt");
  });
});
