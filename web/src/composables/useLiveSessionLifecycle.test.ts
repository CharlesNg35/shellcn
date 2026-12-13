import { beforeEach, describe, expect, it } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { defineComponent } from "vue";
import ToastService from "primevue/toastservice";
import { useAuthStore } from "@/stores/auth";
import { resetSession } from "@/stores/session";
import { useWorkspaceStore } from "@/stores/workspace";
import { workspaceStorageKey } from "@/stores/workspacePersistence";
import { useLiveSessionLifecycle } from "./useLiveSessionLifecycle";

const saved = JSON.stringify({
  views: {
    c1: {
      activeViewId: "detail:x",
      views: [
        {
          id: "detail:x",
          title: "x",
          kind: "detail",
          ref: { kind: "pod", name: "x", uid: "x" },
        },
      ],
    },
  },
  layouts: {},
  dock: {},
});

function signIn(id: string) {
  useAuthStore().user = { id, username: id } as never;
}

function mountLifecycle() {
  const pinia = createPinia();
  setActivePinia(pinia);
  return mount(
    defineComponent({
      setup() {
        useLiveSessionLifecycle();
        return () => null;
      },
    }),
    { global: { plugins: [pinia, ToastService] } },
  );
}

describe("workspace snapshot lifecycle", () => {
  beforeEach(() => localStorage.clear());

  it("restores the signed-in user's tabs and marks details for refetch", async () => {
    localStorage.setItem(workspaceStorageKey("u1"), saved);
    mountLifecycle();
    signIn("u1");
    await flushPromises();
    expect(useWorkspaceStore().activeView("c1")).toMatchObject({
      id: "detail:x",
      restored: true,
    });
  });

  it("saves the open tabs right away when the page is hidden", async () => {
    mountLifecycle();
    signIn("u1");
    await flushPromises();
    useWorkspaceStore().openView("c1", {
      id: "detail:y",
      title: "y",
      kind: "detail",
      ref: { kind: "pod", name: "y", uid: "y" },
      listParams: { namespace: "prod" },
    });
    window.dispatchEvent(new Event("pagehide"));
    const raw = localStorage.getItem(workspaceStorageKey("u1"));
    expect(raw).toContain('"detail:y"');
    expect(raw).toContain('"namespace":"prod"');
  });

  it("keeps each table's column layout across a reload, but not its filters", async () => {
    mountLifecycle();
    signIn("u1");
    await flushPromises();
    useWorkspaceStore().setTableState("c1|pg.rows|{}|", {
      filterText: "secret-value",
      sort: [],
      where: [{ field: "email", op: "eq", value: "a@b.c" }],
      first: 0,
      pageSize: 50,
      columns: { widths: { email: 320 }, hidden: ["notes"] },
    });
    window.dispatchEvent(new Event("pagehide"));
    const raw = localStorage.getItem(workspaceStorageKey("u1"))!;
    expect(raw).not.toContain("secret-value");
    expect(raw).not.toContain("a@b.c");

    mountLifecycle();
    signIn("u1");
    await flushPromises();
    const state = useWorkspaceStore().tableState("c1|pg.rows|{}|", {
      filterText: "",
      sort: [{ field: "id", desc: true }],
      where: [],
      first: 0,
      pageSize: 50,
    });
    expect(state.columns).toEqual({
      widths: { email: 320 },
      hidden: ["notes"],
    });
    expect(state.sort).toEqual([{ field: "id", desc: true }]);
    expect(state.filterText).toBe("");
  });

  it("removes the saved workspace on sign-out", async () => {
    localStorage.setItem(workspaceStorageKey("u1"), saved);
    mountLifecycle();
    signIn("u1");
    await flushPromises();

    useAuthStore().user = null;
    resetSession();
    expect(localStorage.getItem(workspaceStorageKey("u1"))).toBeNull();
  });

  it("keeps the workspace when the session merely expires", async () => {
    localStorage.setItem(workspaceStorageKey("u1"), saved);
    mountLifecycle();
    signIn("u1");
    await flushPromises();

    useAuthStore().user = null;
    await flushPromises();
    expect(localStorage.getItem(workspaceStorageKey("u1"))).toBe(saved);
  });

  it("removes a workspace left by another user's expired session after a reload", async () => {
    localStorage.setItem(workspaceStorageKey("u1"), saved);
    localStorage.setItem(workspaceStorageKey("u2"), saved);
    localStorage.setItem("unrelated", "kept");
    mountLifecycle();
    signIn("u2");
    await flushPromises();
    expect(localStorage.getItem(workspaceStorageKey("u1"))).toBeNull();
    expect(localStorage.getItem(workspaceStorageKey("u2"))).not.toBeNull();
    expect(localStorage.getItem("unrelated")).toBe("kept");
  });

  it("removes the previous user's workspace when another user signs in", async () => {
    localStorage.setItem(workspaceStorageKey("u1"), saved);
    mountLifecycle();
    signIn("u1");
    await flushPromises();
    useAuthStore().user = null;
    await flushPromises();

    signIn("u2");
    await flushPromises();
    expect(localStorage.getItem(workspaceStorageKey("u1"))).toBeNull();
  });
});
