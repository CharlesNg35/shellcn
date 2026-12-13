import { describe, it, expect, afterEach, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { installFetch } from "@/test/fetchMock";
import DocumentPanel from "./DocumentPanel.vue";

const cm = vi.hoisted(() => ({
  create: vi.fn<
    (
      parent: HTMLElement,
      opts: { value: string; language?: string },
    ) => { view: { destroy(): void } }
  >(() => ({ view: { destroy() {} } })),
  openSearch: vi.fn(),
}));

vi.mock("../../codemirror", () => ({
  createCodeMirrorEditor: cm.create,
  openEditorSearch: cm.openSearch,
  setEditorValue: () => {},
  setEditorLanguage: () => {},
  setEditorReadOnly: () => {},
  syncCodeMirrorTheme: () => {},
}));

afterEach(() => {
  vi.unstubAllGlobals();
  cm.create.mockClear();
  cm.openSearch.mockClear();
});

const DDL = 'CREATE TABLE "public"."customers" (\n    "id" bigint NOT NULL\n);';

describe("DocumentPanel text content", () => {
  function mountDDL() {
    installFetch(() => ({
      body: { schema: "public", name: "customers", definition: DDL },
    }));
    return mount(DocumentPanel, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        source: { routeId: "postgresql.table.ddl" },
        config: { contentField: "definition", language: "postgresql" },
      },
    });
  }

  it("shows the content field as highlighted text instead of a JSON tree", async () => {
    const w = mountDDL();
    await flushPromises();
    await flushPromises();

    expect(w.text()).not.toContain("definition");
    expect(w.findAll("button").some((b) => b.text() === "Raw")).toBe(false);
    expect(cm.create).toHaveBeenCalledTimes(1);
    const opts = cm.create.mock.calls[0][1];
    expect(opts.value).toBe(DDL);
    expect(opts.language).toBe("postgresql");
    w.unmount();
  });

  it("copies the text, not the JSON envelope", async () => {
    const writeText = vi.fn(() => Promise.resolve());
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    const w = mountDDL();
    await flushPromises();

    await w.find('[data-test="document-copy"]').trigger("click");
    await flushPromises();
    expect(writeText).toHaveBeenCalledWith(DDL);
    w.unmount();
  });

  it("opens the editor search on Ctrl+F", async () => {
    const w = mountDDL();
    await flushPromises();
    await flushPromises();

    await w.trigger("keydown", { key: "f", ctrlKey: true });
    await flushPromises();
    expect(cm.openSearch).toHaveBeenCalledTimes(1);
    w.unmount();
  });
});

describe("DocumentPanel", () => {
  it("switches the tree to the raw view and opens search on Ctrl+F", async () => {
    installFetch(() => ({ body: { State: { Status: "running" } } }));
    const w = mount(DocumentPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "docker.container.inspect" },
      },
    });
    await flushPromises();
    expect(w.find(".shellcn-codemirror-host").exists()).toBe(false);

    await w.trigger("keydown", { key: "F", metaKey: true });
    await flushPromises();
    await flushPromises();

    expect(w.find(".shellcn-codemirror-host").exists()).toBe(true);
    expect(cm.openSearch).toHaveBeenCalledTimes(1);
  });

  it("renders fetched JSON as an expandable tree and can switch to raw mode", async () => {
    installFetch(() => ({ body: { State: { Status: "running" } } }));

    const w = mount(DocumentPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "docker.container.inspect" },
      },
    });
    await flushPromises();

    expect(w.text()).toContain("State");
    expect(w.text()).toContain("Status");

    await w
      .findAll("button")
      .find((b) => b.text() === "Raw")!
      .trigger("click");
    await flushPromises();
    expect(w.find(".shellcn-codemirror-host").exists()).toBe(true);
  });

  it("keeps the current document visible during refresh", async () => {
    let calls = 0;
    let resolveRefresh: ((value: Response) => void) | undefined;
    vi.stubGlobal(
      "fetch",
      vi.fn(() => {
        calls += 1;
        if (calls === 1) {
          return Promise.resolve(
            new Response(JSON.stringify({ State: { Status: "running" } }), {
              headers: { "Content-Type": "application/json" },
            }),
          );
        }
        return new Promise((resolve) => {
          resolveRefresh = resolve;
        });
      }),
    );

    const w = mount(DocumentPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "docker.container.inspect" },
      },
    });
    await flushPromises();

    await w
      .findAll("button")
      .find((button) => button.text().includes("Refresh"))!
      .trigger("click");
    await flushPromises();

    expect(w.find('[data-test="skeleton-list"]').exists()).toBe(false);
    expect(w.text()).toContain("running");

    resolveRefresh?.(
      new Response(JSON.stringify({ State: { Status: "healthy" } }), {
        headers: { "Content-Type": "application/json" },
      }),
    );
    await flushPromises();

    expect(w.text()).toContain("healthy");
  });
});
