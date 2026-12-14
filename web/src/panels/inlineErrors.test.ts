import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { effectScope, ref } from "vue";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { installFetch } from "@/test/fetchMock";
import { seedConnection } from "@/test/seedConnection";
import { setApiErrorHandler } from "@/api/client";
import FileBrowserPanel from "./file/FileBrowserPanel.vue";
import KVPanel from "./specialized/KVPanel.vue";
import FormPanel from "./form/FormPanel.vue";
import CodeEditorPanel from "./streaming/CodeEditorPanel.vue";
import { useKVMembers } from "./specialized/kv/useKVMembers";
import { useQueryHistory } from "./query/useQueryHistory";

// Each loader below shows a failed load in place with Retry, so the app-wide
// error toast (the API error handler) must not report it a second time.
const reported: number[] = [];

beforeEach(() => {
  setActivePinia(createPinia());
  seedConnection();
  reported.length = 0;
  setApiErrorHandler((err) => reported.push(err.status));
  installFetch(() => ({ status: 500, body: { error: "upstream down" } }));
});
afterEach(() => {
  setApiErrorHandler(null);
  vi.unstubAllGlobals();
});

function expectInlineOnly(text: string): void {
  expect(text).toContain("upstream down");
  expect(text).toContain("Retry");
  expect(reported).toEqual([]);
}

describe("loaders that show their failure in place are not toasted again", () => {
  it("file listing", async () => {
    const w = mount(FileBrowserPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "ssh.sftp.list", params: { path: "/" } },
        config: { pathParam: "path", routes: { read: "ssh.sftp.read" } },
      },
    });
    await flushPromises();
    expectInlineOnly(w.text());
    w.unmount();
  });

  it("key-value keys", async () => {
    const w = mount(KVPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "kv.list" },
        config: { readRouteId: "kv.read" },
      },
      global: { stubs: { CodeTextEditor: true, AppIcon: true } },
    });
    await flushPromises();
    expectInlineOnly(w.text());
    w.unmount();
  });

  it("key-value members", async () => {
    const scope = effectScope();
    const m = scope.run(() =>
      useKVMembers({
        connectionId: () => "c1",
        ctx: () => ({}),
        routes: ref({ list: "kv.members" }),
        keyParams: ref({ key: "scores" }),
        type: ref("zset"),
        guard: async () => {},
      }),
    )!;
    await m.reload();
    expect(m.error.value).toContain("upstream down");
    expect(reported).toEqual([]);
    scope.stop();
  });

  it("form schema", async () => {
    const w = mount(FormPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "proxmox.vm.config" },
        config: { submitRouteId: "proxmox.vm.config.update" },
      },
    });
    await flushPromises();
    expectInlineOnly(w.text());
    w.unmount();
  });

  it("code editor document", async () => {
    const w = mount(CodeEditorPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "kubernetes.resource.yaml" },
        config: { language: "yaml" },
      },
    });
    await flushPromises();
    expectInlineOnly(w.text());
    w.unmount();
  });

  it("query history load more", async () => {
    vi.unstubAllGlobals();
    let calls = 0;
    installFetch((url) => {
      calls++;
      if (url.includes("saved-queries")) return { body: [] };
      return calls <= 2
        ? {
            body: {
              items: [{ id: "h1", query: "select 1", status: "ok" }],
              hasMore: true,
            },
          }
        : { status: 500, body: { error: "upstream down" } };
    });
    const scope = effectScope();
    const h = scope.run(() => useQueryHistory("c1", ref(true)))!;
    await h.refresh();
    const failures: string[] = [];
    await h.loadMore((e) => failures.push(e.message));
    expect(failures).toEqual(["upstream down"]);
    expect(h.history.value).toHaveLength(1);
    expect(reported).toEqual([]);
    scope.stop();
  });

  it("query history", async () => {
    const scope = effectScope();
    const h = scope.run(() => useQueryHistory("c1", ref(true)))!;
    await h.refresh();
    expect(h.error.value).toContain("upstream down");
    expect(reported).toEqual([]);
    scope.stop();
  });
});
