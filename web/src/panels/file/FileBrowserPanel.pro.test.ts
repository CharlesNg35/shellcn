import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { nextTick } from "vue";
import { createPinia, setActivePinia } from "pinia";
import { installFetch } from "@/test/fetchMock";
import type { FileBrowserConfig } from "@/types/projection";
import FileBrowserPanel from "./FileBrowserPanel.vue";
import FileToolbar from "./FileToolbar.vue";
import ResourceContextMenu from "../shared/ResourceContextMenu.vue";

vi.mock("../../codemirror", () => ({
  createCodeMirrorEditor: () => ({ value: "", view: { destroy() {} } }),
  editorValue: () => "",
  setEditorValue: () => {},
  setEditorLanguage: () => {},
  setEditorReadOnly: () => {},
  syncCodeMirrorTheme: () => {},
}));

const entries = [
  { name: "file10.txt", path: "/srv/file10.txt", isDir: false, size: 10 },
  { name: "file2.txt", path: "/srv/file2.txt", isDir: false, size: 900 },
  { name: ".env", path: "/srv/.env", isDir: false, size: 1 },
  {
    name: "app",
    path: "/srv/app",
    isDir: true,
    mode: "drwxr-xr-x",
    owner: "root",
  },
];

const config: FileBrowserConfig & Record<string, unknown> = {
  pathParam: "path",
  routes: {
    read: "t.files.read",
    download: "t.files.download",
    search: "t.files.search",
  },
};

let urls: string[] = [];

let bodies: unknown[] = [];

function mountPanel(
  realTransitions = false,
  extra: Record<string, unknown> = {},
) {
  urls = [];
  bodies = [];
  installFetch((url, init) => {
    urls.push(url);
    if (init?.body) bodies.push(JSON.parse(String(init.body)));
    if (url.includes("t.files.copy")) return { body: { ok: true } };
    if (url.includes("t.object.presign"))
      return {
        body: { url: "https://bucket.s3/file2.txt?sig=1", expiresIn: 86400 },
      };
    if (url.includes("t.files.search"))
      return {
        body: {
          items: [
            {
              name: "app.conf",
              path: "/srv/app/app.conf",
              isDir: false,
              size: 3,
            },
          ],
          truncated: true,
          reason: "depth",
          scanned: 4,
        },
      };
    if (url.includes("t.files.read"))
      return { body: { encoding: "utf8", content: "x", size: 1 } };
    const path = new URL(url, "http://h").searchParams.get("p.path");
    if (path === "/srv/app")
      return {
        body: {
          items: [
            {
              name: "app.conf",
              path: "/srv/app/app.conf",
              isDir: false,
              size: 3,
            },
          ],
          path: "/srv/app",
        },
      };
    return { body: { items: entries, path: "/srv", rootLabel: "my-bucket" } };
  });
  return mount(FileBrowserPanel, {
    attachTo: document.body,
    global: realTransitions ? { stubs: { transition: false } } : {},
    props: {
      connectionId: "c1",
      source: { routeId: "t.files.list", params: { path: "/srv" } },
      config: { ...config, ...extra },
    },
  });
}

function names(w: ReturnType<typeof mountPanel>): string[] {
  return w
    .findAll('[role="row"][data-row]')
    .map((b) => b.attributes("aria-label")!.replace(/^(Open|Select) /, ""));
}

beforeEach(() => {
  setActivePinia(createPinia());
  localStorage.clear();
});
afterEach(() => {
  vi.unstubAllGlobals();
});

describe("FileBrowserPanel browsing", () => {
  it("hides dotfiles until asked and remembers the choice", async () => {
    const w = mountPanel();
    await flushPromises();
    expect(names(w)).toEqual(["app", "file2.txt", "file10.txt"]);
    expect(w.text()).toContain("1 hidden");

    w.findComponent(FileToolbar).vm.$emit("update:showHidden", true);
    await flushPromises();
    expect(names(w)).toContain(".env");
    expect(localStorage.getItem("shellcn.files.showHidden")).toBe("true");
  });

  it("sorts from the column headers, folders first", async () => {
    const w = mountPanel();
    await flushPromises();
    await w.get('button[aria-label="Sort by size"]').trigger("click");
    await nextTick();
    expect(names(w)).toEqual(["app", "file2.txt", "file10.txt"]);
    await w
      .get('button[aria-label^="Size, sorted descending"]')
      .trigger("click");
    await nextTick();
    expect(names(w)).toEqual(["app", "file10.txt", "file2.txt"]);
  });

  it("shows permission and owner columns when the backend reports them", async () => {
    const w = mountPanel();
    await flushPromises();
    expect(w.find('button[aria-label="Sort by permissions"]').exists()).toBe(
      true,
    );
    expect(w.text()).toContain("drwxr-xr-x");
    expect(w.text()).toContain("root");
  });

  it("keeps the preview closed until asked for, then remembers it", async () => {
    const w = mountPanel();
    await flushPromises();
    const panels = () =>
      w.findAll(
        '[data-pc-name="splitter"] [data-pc-name="splitter"] > [data-pc-name="splitterpanel"]',
      );
    const reads = () => urls.filter((u) => u.includes(".read")).length;
    await w.get('[role="row"][aria-label="file2.txt"]').trigger("click");
    await flushPromises();
    expect(panels()[1]!.classes()).toContain("hidden");
    expect(reads()).toBe(0);

    await w.get('button[aria-label="Show preview pane"]').trigger("click");
    await flushPromises();
    expect(panels()[1]!.classes()).not.toContain("hidden");
    expect(reads()).toBe(1);
    expect(localStorage.getItem("shellcn.files.preview")).toBe("true");

    await w.get('button[aria-label="Close preview"]').trigger("click");
    await flushPromises();
    expect(panels()[1]!.classes()).toContain("hidden");
    expect(localStorage.getItem("shellcn.files.preview")).toBe("false");
  });

  it("names the bucket at the root and opens a typed path with Ctrl+L", async () => {
    const w = mountPanel();
    await flushPromises();
    expect(w.get('nav[aria-label="Breadcrumb"]').text()).toContain("my-bucket");

    await w
      .get('nav[aria-label="Breadcrumb"]')
      .trigger("keydown", { key: "l", ctrlKey: true });
    await flushPromises();
    const input = w.get('input[aria-label="Folder path"]');
    await input.setValue("/srv/app/");
    await w.get('form[aria-label="Go to folder"]').trigger("submit");
    await flushPromises();
    expect(urls.at(-1)).toContain("p.path=%2Fsrv%2Fapp");
    expect(names(w)).toEqual(["app.conf"]);
  });

  it("searches subfolders and shows a found file in its folder", async () => {
    const w = mountPanel();
    await flushPromises();
    w.findComponent(FileToolbar).vm.$emit("search", "conf");
    await flushPromises();

    const search = urls.find((u) => u.includes("t.files.search"))!;
    expect(search).toContain("p.path=%2Fsrv");
    expect(search).toContain("p.q=conf");
    expect(w.text()).toContain("1 match for “conf” in /srv");
    expect(w.text()).toContain("Deeper folders were not searched");

    await w
      .get('[role="option"][aria-label="/srv/app/app.conf"]')
      .trigger("click");
    await flushPromises();
    expect(w.find('[aria-label="Search results"]').exists()).toBe(false);
    expect(
      w.get('[role="row"][aria-label="app.conf"]').attributes("aria-current"),
    ).toBe("true");
  });

  it("stops a running search when the user leaves it", async () => {
    const w = mountPanel();
    await flushPromises();
    let aborted = false;
    vi.stubGlobal(
      "fetch",
      vi.fn(
        (_url: string, init?: RequestInit) =>
          new Promise((_resolve, reject) => {
            init?.signal?.addEventListener("abort", () => {
              aborted = true;
              reject(new DOMException("aborted", "AbortError"));
            });
          }),
      ),
    );
    w.findComponent(FileToolbar).vm.$emit("search", "conf");
    await flushPromises();
    expect(w.text()).toContain("Searching for “conf”");
    const back = w
      .findAll("button")
      .find((b) => b.text().includes("Back to folder"))!;
    await back.trigger("click");
    await flushPromises();
    expect(aborted).toBe(true);
  });

  it("opens the shared row menu by right-click and from the keyboard, and gives focus back on close", async () => {
    const w = mountPanel(true);
    await flushPromises();
    const row = w.get('[role="row"][aria-label="file2.txt"]');
    await row.trigger("contextmenu");
    await flushPromises();
    const menu = () =>
      document.querySelector('[data-test="grid-context-menu"]');
    expect(menu()?.textContent).toContain("Preview");
    expect(menu()?.textContent).toContain("Download");
    expect(menu()?.textContent).toContain("Copy path");

    await row.trigger("keydown", { key: "F10", shiftKey: true });
    await flushPromises();
    const popup = document.querySelector('[data-test="grid-row-menu"]');
    expect(popup?.textContent).toContain("Copy path");

    (document.activeElement as HTMLElement | null)?.blur();
    w.findComponent(ResourceContextMenu).vm.hide();
    await flushPromises();
    await new Promise((r) => setTimeout(r, 50));
    await flushPromises();
    expect(document.activeElement).toBe(row.element);
  });

  it("shares a time-limited link to a file, never to a folder", async () => {
    const w = mountPanel(false, {
      routes: { ...config.routes, link: "t.object.presign" },
    });
    await flushPromises();
    const menu = () =>
      document.querySelector('[data-test="grid-context-menu"]');
    await w.get('[role="row"][aria-label="app"]').trigger("contextmenu");
    await flushPromises();
    expect(menu()?.textContent).not.toContain("Share link");

    await w.get('[role="row"][aria-label="file2.txt"]').trigger("contextmenu");
    await flushPromises();
    const item = [
      ...menu()!.querySelectorAll<HTMLElement>("[role=menuitem]"),
    ].find((el) => el.textContent?.includes("Share link"))!;
    (item.querySelector<HTMLElement>("a, div") ?? item).click();
    await flushPromises();
    expect(document.body.textContent).toContain("Share file2.txt");

    const expiry = document.querySelector('[data-test="file-link-expiry"]');
    expect(expiry?.textContent).toContain("1 hour");
    (
      document.querySelector('[data-test="file-link-create"]') as HTMLElement
    ).click();
    await flushPromises();
    const sent = new URL(
      urls.find((u) => u.includes("t.object.presign"))!,
      "http://h",
    );
    expect(sent.searchParams.get("p.path")).toBe("/srv/file2.txt");
    expect(sent.searchParams.get("p.expiry")).toBe("3600");
    const result = document.querySelector('[data-test="file-link-result"]');
    expect(result?.querySelector("input")?.value).toBe(
      "https://bucket.s3/file2.txt?sig=1",
    );
    expect(result?.textContent).toContain("Expires");
  });

  it("splits into two panes with F7 and copies a selection to the other one", async () => {
    const w = mountPanel(false, {
      writable: true,
      routes: { ...config.routes, copy: "t.files.copy" },
    });
    await flushPromises();
    await w
      .get('nav[aria-label="Breadcrumb"]')
      .trigger("keydown", { key: "F7" });
    await flushPromises();
    const panes = () => w.findAll('[role="region"][aria-label$="pane"]');
    expect(panes()).toHaveLength(2);

    const right = panes()[1]!;
    await right.get('[role="row"][aria-label="app"]').trigger("click");
    await flushPromises();
    const left = panes()[0]!;
    await left
      .findAll('input[type="checkbox"]')
      .find((c) => c.attributes("aria-label") === "Select file2.txt")!
      .trigger("change");
    await flushPromises();
    const copy = left
      .findAll("button")
      .find((b) => b.text().includes("Copy to other pane"))!;
    await copy.trigger("click");
    await flushPromises();
    expect(urls.some((u) => u.includes("t.files.copy"))).toBe(true);
    expect(bodies.at(-1)).toMatchObject({
      paths: ["/srv/file2.txt"],
      destination: "/srv/app",
    });
  });
});
