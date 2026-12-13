import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { installFetch, type MockResult } from "@/test/fetchMock";
import { SlowXHR } from "@/test/slowXhr";
import type { FileBrowserConfig, FileEntry } from "@/types/projection";
import FileBrowserPanel from "./FileBrowserPanel.vue";
import FileToolbar from "./FileToolbar.vue";

vi.mock("../../codemirror", async () =>
  (await import("./testing/codemirrorMock")).codemirrorMockModule(),
);

const entries: FileEntry[] = [
  { name: "logs", path: "/logs", isDir: true, mode: "drwxr-x---" },
  {
    name: "app.sh",
    path: "/app.sh",
    isDir: false,
    size: 10,
    mode: "-rwxr-x---",
  },
  {
    name: "notes.txt",
    path: "/notes.txt",
    isDir: false,
    size: 5,
    mode: "-rw-r--r--",
  },
];

function config(): FileBrowserConfig & Record<string, unknown> {
  return {
    pathParam: "path",
    routes: {
      read: "t.files.read",
      delete: "t.files.delete",
      copy: "t.files.copy",
      chmod: "t.files.chmod",
    },
    upload: { routeId: "t.files.upload", fieldName: "files", maxBytes: 1000 },
    writable: true,
  };
}

type Call = { url: string; init?: RequestInit };

async function mountPanel(
  handle: (call: Call) => MockResult | undefined = () => undefined,
) {
  const calls: Call[] = [];
  installFetch((url, init) => {
    const call = { url, init };
    calls.push(call);
    const custom = handle(call);
    if (custom) return custom;
    if (url.includes("t.files.list"))
      return { body: { items: entries, nextCursor: "", path: "/" } };
    return { body: { ok: true } };
  });
  const w = mount(FileBrowserPanel, {
    attachTo: document.body,
    props: {
      connectionId: "c1",
      source: { routeId: "t.files.list", params: { path: "/" } },
      config: config(),
    },
  });
  await flushPromises();
  return { w, calls };
}

async function check(w: ReturnType<typeof mount>, name: string) {
  await w
    .findAll('input[type="checkbox"]')
    .find((c) => c.attributes("aria-label") === `Select ${name}`)!
    .trigger("change");
  await flushPromises();
}

function bodyButton(text: string): HTMLButtonElement {
  // Dialogs teleport to the end of body, so the last match is the dialog's.
  const matches = [...document.body.querySelectorAll("button")].filter(
    (b) => b.textContent?.trim() === text,
  );
  const found = matches.at(-1);
  if (!found) throw new Error(`no button "${text}"`);
  return found;
}

async function clickPanel(w: ReturnType<typeof mount>, text: string) {
  await w
    .findAll("button")
    .find((b) => b.text().trim() === text)!
    .trigger("click");
  await flushPromises();
}

const deletes = (calls: Call[]) =>
  calls.filter((c) => c.init?.method === "DELETE");
const listCalls = (calls: Call[]) =>
  calls.filter((c) => c.url.includes("t.files.list"));

beforeEach(() => setActivePinia(createPinia()));
afterEach(() => {
  document.body.innerHTML = "";
  vi.unstubAllGlobals();
});
// A panel left mounted keeps reacting to shared localStorage keys: when a
// later test opens the second pane, every earlier panel opens one too.
// Registered after the hook above because after-hooks run in reverse, so
// panels unmount while their DOM is still attached.
enableAutoUnmount(afterEach);

describe("FileBrowserPanel safety", () => {
  it("drops selected items the filter hides, so bulk actions match the count", async () => {
    const { w, calls } = await mountPanel();
    await check(w, "app.sh");
    await check(w, "notes.txt");
    expect(w.text()).toContain("2 selected");

    w.findComponent(FileToolbar).vm.$emit("update:filter", "notes");
    await flushPromises();
    expect(w.text()).toContain("1 selected");

    await clickPanel(w, "Delete");
    bodyButton("Delete").click();
    await flushPromises();
    expect(deletes(calls).map((c) => c.url)).toEqual([
      expect.stringContaining("p.path=%2Fnotes.txt"),
    ]);
  });

  it("prefills chmod with the current mode and warns before locking folders", async () => {
    const { w } = await mountPanel();
    await check(w, "app.sh");
    await clickPanel(w, "Permissions");
    const input = document.body.querySelector(
      'input[aria-label="Octal permission mode"]',
    ) as HTMLInputElement;
    expect(input.value).toBe("0750");

    bodyButton("Cancel").click();
    await flushPromises();
    await check(w, "logs");
    await clickPanel(w, "Permissions");
    const modeInput = document.body.querySelector(
      'input[aria-label="Octal permission mode"]',
    ) as HTMLInputElement;
    modeInput.value = "0644";
    modeInput.dispatchEvent(new Event("input"));
    await flushPromises();
    expect(document.body.textContent).toContain("execute");
  });

  it("reports partial bulk delete failures, refreshes, and keeps the failures selected", async () => {
    const { w, calls } = await mountPanel(({ url, init }) =>
      init?.method === "DELETE" && url.includes("app.sh")
        ? { status: 403, body: { error: "forbidden" } }
        : undefined,
    );
    await check(w, "app.sh");
    await check(w, "notes.txt");
    const listsBefore = listCalls(calls).length;

    await clickPanel(w, "Delete");
    bodyButton("Delete").click();
    await flushPromises();

    expect(deletes(calls)).toHaveLength(2);
    expect(document.body.textContent).toContain("Deleted 1 of 2");
    expect(document.body.textContent).toContain("app.sh");
    expect(listCalls(calls).length).toBeGreaterThan(listsBefore);
    expect(w.text()).toContain("1 selected");
  });

  it("states that deleting a folder removes its contents and asks for recursion explicitly", async () => {
    const { w, calls } = await mountPanel();
    await check(w, "logs");
    await clickPanel(w, "Delete");
    expect(document.body.textContent).toContain("everything inside");

    bodyButton("Delete").click();
    await flushPromises();
    expect(deletes(calls)[0]!.url).toContain("p.recursive=1");
  });

  it("asks before an upload replaces existing files, then retries with consent", async () => {
    const { w } = await mountPanel();
    vi.stubGlobal("XMLHttpRequest", SlowXHR);
    SlowXHR.reset();
    w.findComponent(FileToolbar).vm.$emit("upload", {
      files: [new File(["hi"], "notes.txt")],
    });
    await flushPromises();
    expect(SlowXHR.latest!.url).not.toContain("overwrite");
    SlowXHR.latest!.respond(409, {
      error: "conflict: notes.txt already exists in /",
    });
    await flushPromises();

    expect(document.body.textContent).toContain("notes.txt already exists");
    bodyButton("Replace").click();
    await flushPromises();

    expect(SlowXHR.instances).toHaveLength(2);
    expect(SlowXHR.latest!.url).toContain("p.overwrite=1");
  });

  it("offers to replace existing items when a copy conflicts", async () => {
    const { w, calls } = await mountPanel(({ url, init }) => {
      if (!url.includes("t.files.copy")) return undefined;
      const body = JSON.parse(String(init?.body));
      return body.overwrite
        ? { body: { ok: true } }
        : {
            status: 409,
            body: { error: "conflict: notes.txt already exists" },
          };
    });
    await check(w, "notes.txt");
    await clickPanel(w, "Copy");
    bodyButton("Copy").click();
    await flushPromises();
    expect(document.body.textContent).toContain("already exists");

    bodyButton("Replace existing").click();
    await flushPromises();
    const copies = calls.filter((c) => c.url.includes("t.files.copy"));
    expect(JSON.parse(String(copies.at(-1)!.init?.body)).overwrite).toBe(true);
  });

  it("opens a file from the keyboard with Enter", async () => {
    const { w, calls } = await mountPanel();
    await w.find('[role="row"][aria-label="notes.txt"]').trigger("keydown", {
      key: "Enter",
    });
    await flushPromises();
    expect(calls.some((c) => c.url.includes("t.files.read"))).toBe(true);
  });
});
