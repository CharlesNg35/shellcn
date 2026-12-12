import { describe, it, expect, beforeEach, afterEach } from "vitest";
import { setActivePinia, createPinia } from "pinia";
import { KEEP_ALIVE_WORKBENCH_TABS_MAX } from "./sessionLimits";
import {
  DEFAULT_TREE_SIDEBAR_WIDTH,
  MAX_TREE_SIDEBAR_WIDTH,
  MIN_TREE_SIDEBAR_WIDTH,
  TREE_SIDEBAR_COLLAPSE_THRESHOLD,
  useWorkspaceStore,
} from "./workspace";
import { onLifecycleNotice, type LifecycleNotice } from "./lifecycleNotices";
import {
  parseWorkspaceSnapshot,
  snapshotWorkspace,
} from "./workspacePersistence";
import { useDockStore } from "./dock";

beforeEach(() => {
  setActivePinia(createPinia());
});

const detail = (uid: string) => ({
  id: `detail:${uid}`,
  title: uid,
  kind: "detail" as const,
  ref: { kind: "container", name: uid, uid },
  row: { ref: { kind: "container", name: uid, uid } },
});

describe("workspace store", () => {
  it("tracks active connection and dedupes recents (most-recent first)", () => {
    const ws = useWorkspaceStore();
    ws.open("a");
    ws.open("b");
    ws.open("a");
    expect(ws.activeConnectionId).toBe("a");
    expect(ws.recent).toEqual(["a", "b"]);
  });

  it("caps recents at ten", () => {
    const ws = useWorkspaceStore();
    for (let i = 0; i < 15; i++) ws.open(`c${i}`);
    expect(ws.recent).toHaveLength(10);
    expect(ws.recent[0]).toBe("c14");
  });

  it("tracks connected ids in least-recent to most-recent order", () => {
    const ws = useWorkspaceStore();
    ws.setConnected("a", true);
    ws.setConnected("b", true);
    ws.setConnected("a", true);
    expect(ws.connectedIds()).toEqual(["b", "a"]);

    ws.setConnected("b", false);
    expect(ws.connectedIds()).toEqual(["a"]);
  });

  it("opens multiple views (deduped) as a tab strip and tracks the active one", () => {
    const ws = useWorkspaceStore();
    ws.open("a");
    ws.openView("a", detail("x1"));
    ws.openView("a", detail("x2"));
    ws.openView("a", detail("x1")); // dedupe + re-activate
    expect(ws.view("a").views.map((v) => v.id)).toEqual([
      "detail:x1",
      "detail:x2",
    ]);
    expect(ws.activeView("a")?.id).toBe("detail:x1");
  });

  it("reuses the active preview tab until it is pinned", () => {
    const ws = useWorkspaceStore();
    ws.openPreviewView("a", detail("x1"));
    ws.openPreviewView("a", detail("x2"));
    expect(ws.view("a").views.map((v) => v.id)).toEqual(["detail:x2"]);
    expect(ws.activeView("a")?.preview).toBe(true);

    ws.pinView("a", "detail:x2");
    ws.openPreviewView("a", detail("x3"));
    expect(ws.view("a").views.map((v) => v.id)).toEqual([
      "detail:x2",
      "detail:x3",
    ]);
    expect(ws.view("a").views.find((v) => v.id === "detail:x2")?.preview).toBe(
      false,
    );
    expect(ws.activeView("a")?.id).toBe("detail:x3");
    expect(ws.activeView("a")?.preview).toBe(true);
  });

  it("activates an already-open pinned tab instead of replacing preview state", () => {
    const ws = useWorkspaceStore();
    ws.openPreviewView("a", detail("x1"));
    ws.pinView("a", "detail:x1");
    ws.openPreviewView("a", detail("x2"));
    ws.openPreviewView("a", detail("x1"));
    expect(ws.view("a").views.map((v) => v.id)).toEqual([
      "detail:x1",
      "detail:x2",
    ]);
    expect(ws.activeView("a")?.id).toBe("detail:x1");
    expect(ws.activeView("a")?.preview).toBe(false);
  });

  it("closing the active view falls back to a neighbor", () => {
    const ws = useWorkspaceStore();
    ws.openView("a", detail("x1"));
    ws.openView("a", detail("x2"));
    ws.activateView("a", "detail:x1");
    ws.closeView("a", "detail:x1");
    expect(ws.activeView("a")?.id).toBe("detail:x2");
    ws.closeView("a", "detail:x2");
    expect(ws.activeView("a")).toBeUndefined();
    expect(ws.view("a").views).toHaveLength(0);
  });

  it("caps open views and auto-closes the oldest non-active tab", () => {
    const ws = useWorkspaceStore();
    for (let i = 0; i < KEEP_ALIVE_WORKBENCH_TABS_MAX + 3; i++)
      ws.openView("a", detail(`x${i}`));
    const c = ws.view("a");
    expect(c.views).toHaveLength(KEEP_ALIVE_WORKBENCH_TABS_MAX);
    // The newest view stays open and active; the oldest were evicted.
    expect(ws.activeView("a")?.id).toBe(
      `detail:x${KEEP_ALIVE_WORKBENCH_TABS_MAX + 2}`,
    );
    expect(c.views.some((v) => v.id === "detail:x0")).toBe(false);
  });

  it("accepts a reordered view list (drag-to-reorder via v-model)", () => {
    const ws = useWorkspaceStore();
    ws.openView("a", detail("x1"));
    ws.openView("a", detail("x2"));
    ws.openView("a", detail("x3"));
    const reordered = [...ws.view("a").views].reverse();
    ws.setViews("a", reordered);
    expect(ws.view("a").views.map((v) => v.id)).toEqual([
      "detail:x3",
      "detail:x2",
      "detail:x1",
    ]);
  });

  it("keeps a list view with its scoping params", () => {
    const ws = useWorkspaceStore();
    ws.openView("a", {
      id: "list:pod:namespace=prod",
      title: "Pods",
      kind: "list",
      resourceKind: "pod",
      params: { namespace: "prod" },
    });
    expect(ws.activeView("a")?.params).toEqual({ namespace: "prod" });
  });

  it("isolates views per connection and survives re-reads (remount-safe)", () => {
    const ws = useWorkspaceStore();
    ws.openView("a", detail("x1"));
    ws.setActiveTab("a", "logs");
    expect(ws.view("b").views).toHaveLength(0);
    expect(ws.view("a").activeTab).toBe("logs");
    expect(ws.view("a").views).toHaveLength(1);
  });

  it("keeps tree sidebar layout in memory per connection", () => {
    const ws = useWorkspaceStore();

    expect(ws.layout("a").treeSidebarWidth).toBe(DEFAULT_TREE_SIDEBAR_WIDTH);
    ws.setTreeSidebarWidth("a", DEFAULT_TREE_SIDEBAR_WIDTH + 40);

    expect(ws.layout("a").treeSidebarWidth).toBe(
      DEFAULT_TREE_SIDEBAR_WIDTH + 40,
    );
    expect(ws.layout("b").treeSidebarWidth).toBe(DEFAULT_TREE_SIDEBAR_WIDTH);
  });

  it("collapses tree sidebar width at the midpoint threshold and clamps the maximum", () => {
    const ws = useWorkspaceStore();

    ws.setTreeSidebarWidth("a", TREE_SIDEBAR_COLLAPSE_THRESHOLD);
    expect(ws.layout("a").treeSidebarWidth).toBe(0);

    ws.setTreeSidebarWidth("a", TREE_SIDEBAR_COLLAPSE_THRESHOLD + 1);
    expect(ws.layout("a").treeSidebarWidth).toBe(MIN_TREE_SIDEBAR_WIDTH);

    ws.setTreeSidebarWidth("a", MIN_TREE_SIDEBAR_WIDTH - 1);
    expect(ws.layout("a").treeSidebarWidth).toBe(MIN_TREE_SIDEBAR_WIDTH);

    ws.setTreeSidebarWidth("a", MIN_TREE_SIDEBAR_WIDTH);
    expect(ws.layout("a").treeSidebarWidth).toBe(MIN_TREE_SIDEBAR_WIDTH);

    ws.setTreeSidebarWidth("a", 9999);
    expect(ws.layout("a").treeSidebarWidth).toBe(MAX_TREE_SIDEBAR_WIDTH);
  });

  it("keeps table query state by stable table identity", () => {
    const ws = useWorkspaceStore();
    const defaults = {
      filterText: "",
      sortField: "name",
      sortOrder: 1,
      first: 0,
      pageSize: 50,
    };
    expect(ws.tableState("c1|pods", defaults)).toEqual(defaults);

    ws.setTableState("c1|pods", {
      filterText: "nginx",
      sortField: "createdAt",
      sortOrder: -1,
      first: 100,
      pageSize: 100,
    });

    expect(ws.tableState("c1|pods", defaults)).toEqual({
      filterText: "nginx",
      sortField: "createdAt",
      sortOrder: -1,
      first: 100,
      pageSize: 100,
    });
    expect(ws.tableState("c1|deployments", defaults)).toEqual(defaults);
  });
});

describe("workspace tab lifecycle", () => {
  let notices: LifecycleNotice[] = [];
  let stop: () => void = () => {};
  beforeEach(() => {
    notices = [];
    stop = onLifecycleNotice((n) => notices.push(n));
  });
  afterEach(() => stop());

  it("auto-closes the least recently used tab, never a pinned one, and says so", () => {
    const ws = useWorkspaceStore();
    for (let i = 0; i < KEEP_ALIVE_WORKBENCH_TABS_MAX; i++)
      ws.openView("a", detail(`x${i}`));
    ws.togglePinned("a", "detail:x0");
    ws.activateView("a", "detail:x1");
    ws.openView("a", detail("new"));

    const ids = ws.view("a").views.map((v) => v.id);
    expect(ids).toContain("detail:x0");
    expect(ids).toContain("detail:x1");
    expect(ids).not.toContain("detail:x2");
    expect(notices).toHaveLength(1);
    expect(notices[0].summary).toContain("x2");
  });

  it("does not replace a pinned preview tab", () => {
    const ws = useWorkspaceStore();
    ws.openPreviewView("a", detail("p1"));
    ws.togglePinned("a", "detail:p1");
    ws.openPreviewView("a", detail("p2"));
    expect(ws.view("a").views.map((v) => v.id)).toEqual([
      "detail:p1",
      "detail:p2",
    ]);
    expect(ws.view("a").views[0].preview).toBe(false);
  });

  it("persists open tabs and dock without live row payloads and restores them", () => {
    const ws = useWorkspaceStore();
    const dock = useDockStore();
    ws.openView("a", {
      ...detail("x1"),
      row: { ref: detail("x1").ref, secretish: "big payload" },
    });
    ws.openView("a", detail("x2"));
    ws.activateView("a", "detail:x1");
    dock.open("a", {
      id: "term",
      title: "Shell",
      panel: "terminal",
      source: { routeId: "x.term", method: "WS" },
      pinned: true,
    });

    const raw = JSON.stringify(
      snapshotWorkspace({
        views: ws.views,
        layouts: ws.layouts,
        dock: dock.states,
      }),
    );
    expect(raw).not.toContain("big payload");

    setActivePinia(createPinia());
    const snapshot = parseWorkspaceSnapshot(raw)!;
    const restored = useWorkspaceStore();
    const restoredDock = useDockStore();
    restored.hydrate(snapshot.views, snapshot.layouts);
    restoredDock.hydrate(snapshot.dock);

    expect(restored.view("a").views.map((v) => v.id)).toEqual([
      "detail:x1",
      "detail:x2",
    ]);
    expect(restored.activeView("a")?.id).toBe("detail:x1");
    expect(restored.activeView("a")?.row?.ref?.uid).toBe("x1");
    expect(restoredDock.state("a").items[0]).toMatchObject({
      id: "term",
      pinned: true,
    });
  });

  it("keeps only short status fields of a detail row and marks it for refetch", () => {
    const ws = useWorkspaceStore();
    ws.openView("a", {
      ...detail("c1"),
      row: {
        ref: detail("c1").ref,
        state: "running",
        restarts: 2,
        healthy: true,
        password: "hunter2",
        api_token: "t0k",
        env: "A=1",
        labels: { team: "x" },
        command: "x".repeat(500),
      },
    });
    const snapshot = parseWorkspaceSnapshot(
      JSON.stringify(
        snapshotWorkspace({ views: ws.views, layouts: ws.layouts, dock: {} }),
      ),
    )!;
    const row = snapshot.views.a.views[0].row!;
    expect(row).toMatchObject({ state: "running", restarts: 2, healthy: true });
    for (const key of ["password", "api_token", "env", "labels", "command"]) {
      expect(row).not.toHaveProperty(key);
    }

    setActivePinia(createPinia());
    const restored = useWorkspaceStore();
    restored.hydrate(snapshot.views, snapshot.layouts);
    expect(restored.activeView("a")?.restored).toBe(true);
    restored.markRefreshed("a", "detail:c1", {
      ref: detail("c1").ref,
      state: "exited",
    });
    expect(restored.activeView("a")).toMatchObject({
      restored: false,
      row: { state: "exited" },
    });
  });

  it("restores dock items by identity and holds confirm-gated or response-derived ones", () => {
    const dock = useDockStore();
    const ref = { kind: "container", name: "web", uid: "c-1" };
    dock.open("a", {
      id: "logs",
      title: "Logs",
      panel: "log_stream",
      source: { routeId: "docker.logs", method: "WS", params: { id: "c-1" } },
      resource: ref,
      record: { ref, name: "web", env: "SECRET=1" },
    });
    dock.open("a", {
      id: "shell",
      title: "Docker Shell",
      panel: "terminal",
      source: { routeId: "docker.engine.shell", method: "WS" },
      requiresConfirm: true,
    });
    dock.open("a", {
      id: "debug",
      title: "Debug",
      panel: "terminal",
      source: {
        routeId: "k8s.debug.attach",
        method: "WS",
        params: { session: "one-off-token" },
      },
      fromResponse: true,
    });

    const raw = JSON.stringify(
      snapshotWorkspace({ views: {}, layouts: {}, dock: dock.states }),
    );
    expect(raw).not.toContain("SECRET=1");
    expect(raw).not.toContain("one-off-token");

    setActivePinia(createPinia());
    const restored = useDockStore();
    restored.hydrate(parseWorkspaceSnapshot(raw)!.dock);
    const [logs, shell, debug] = restored.state("a").items;
    expect(logs).toMatchObject({ held: false, record: { uid: "c-1" } });
    expect(shell.held).toBe(true);
    expect(debug.held).toBe(true);

    restored.resume("a", "shell");
    restored.resume("a", "debug");
    expect(shell.held).toBe(false);
    expect(debug.held).toBe(true);
  });

  it("ignores a corrupt snapshot", () => {
    expect(parseWorkspaceSnapshot("{not json")).toBeNull();
    expect(parseWorkspaceSnapshot(null)).toBeNull();
  });
});
