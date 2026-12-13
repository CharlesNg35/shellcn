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

function mountPanel(realTransitions = false) {
  urls = [];
  installFetch((url) => {
    urls.push(url);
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
      config,
    },
  });
}

function names(w: ReturnType<typeof mountPanel>): string[] {
  return w
    .findAll("button[data-row]")
    .map((b) => b.attributes("aria-label")!.replace(/^(Open|Select) /, ""));
}

beforeEach(() => {
  setActivePinia(createPinia());
  localStorage.clear();
});
afterEach(() => {
  document.body.innerHTML = "";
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

  it("keeps the list full width until a file is selected", async () => {
    const w = mountPanel();
    await flushPromises();
    const panels = () => w.findAll('[data-pc-name="splitterpanel"]');
    expect(panels()[1]!.classes()).toContain("hidden");

    await w.get('button[aria-label="Select file2.txt"]').trigger("click");
    await flushPromises();
    expect(panels()[1]!.classes()).not.toContain("hidden");

    await w.get('button[aria-label="Close preview"]').trigger("click");
    await flushPromises();
    expect(panels()[1]!.classes()).toContain("hidden");
  });

  it("names the bucket at the root and opens a typed path with Ctrl+L", async () => {
    const w = mountPanel();
    await flushPromises();
    expect(w.get('nav[aria-label="Breadcrumb"]').text()).toContain("my-bucket");

    await w.trigger("keydown", { key: "l", ctrlKey: true });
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

    await w.get('button[aria-label="Show /srv/app/app.conf"]').trigger("click");
    await flushPromises();
    expect(w.find('[aria-label="Search results"]').exists()).toBe(false);
    expect(
      w.get('button[aria-label="Select app.conf"]').attributes("aria-current"),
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
    const row = w.get('button[aria-label="Select file2.txt"]');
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
});
