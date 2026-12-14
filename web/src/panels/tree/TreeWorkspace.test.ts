import { ROW_REF } from "@/types/projection";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { defineComponent, h, nextTick } from "vue";
import { reportHeldState } from "../core/heldState";
import TreeWorkspace from "./TreeWorkspace.vue";
import * as dataSource from "@/api/dataSource";
import {
  DEFAULT_TREE_SIDEBAR_WIDTH,
  MAX_TREE_SIDEBAR_WIDTH,
  MIN_TREE_SIDEBAR_WIDTH,
  TREE_SIDEBAR_COLLAPSE_THRESHOLD,
  useWorkspaceStore,
} from "@/stores/workspace";
import { useScopeStore } from "@/stores/scope";
import type { ResourceEvent, Row } from "@/types/projection";
import ConfirmationEventBus from "primevue/confirmationeventbus";
import type { ConfirmationOptions } from "primevue/confirmationoptions";
import { closeScope, useCloseGuardsStore } from "@/stores/closeGuards";

vi.mock("@/api/dataSource", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/dataSource")>();
  return { ...actual, watch: vi.fn(() => vi.fn()) };
});

describe("TreeWorkspace", () => {
  let scrollIntoView: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    setActivePinia(createPinia());
    vi.mocked(dataSource.watch).mockReturnValue(vi.fn());
    // jsdom doesn't implement scrollIntoView, so install a mock rather than spy.
    scrollIntoView = vi.fn();
    Element.prototype.scrollIntoView =
      scrollIntoView as unknown as typeof Element.prototype.scrollIntoView;
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  function mountWorkspace() {
    return mount(TreeWorkspace, {
      props: {
        connectionId: "c1",
        tree: [],
        resources: [],
        actions: [],
      },
      global: {
        stubs: {
          AppIcon: true,
          Button: {
            template: "<button><slot /></button>",
          },
          ResourceTree: true,
          VueDraggable: {
            template: '<div data-test="draggable"><slot /></div>',
          },
        },
      },
    });
  }

  it("lands on the manifest's default node when nothing is open", async () => {
    const wrapper = mount(TreeWorkspace, {
      props: {
        connectionId: "c1",
        defaultNode: "overview",
        tree: [
          { key: "databases", label: "Databases" },
          {
            key: "overview",
            label: "Overview",
            ref: { kind: "server", uid: "srv", name: "Server" },
          },
        ],
        resources: [
          {
            kind: "server",
            title: "Server",
            list: { routeId: "srv.list" },
            detail: { tabs: [] },
          } as never,
        ],
        actions: [],
      },
      global: {
        stubs: { AppIcon: true, ResourceTree: true, DetailView: true },
      },
    });
    await flushPromises();
    const ws = useWorkspaceStore();
    expect(ws.activeView("c1")?.id).toBe("detail:srv");
    wrapper.unmount();
  });

  it("does not replace open views with the default node", async () => {
    const ws = useWorkspaceStore();
    ws.openView("c1", { id: "list:x", title: "X", kind: "list" });
    mount(TreeWorkspace, {
      props: {
        connectionId: "c1",
        defaultNode: "overview",
        tree: [{ key: "overview", label: "Overview" }],
        resources: [],
        actions: [],
      },
      global: { stubs: { AppIcon: true, ResourceTree: true } },
    });
    await flushPromises();
    expect(ws.view("c1").views.map((v) => v.id)).toEqual(["list:x"]);
  });

  it("scrolls the active workbench tab into view when a tab is appended", async () => {
    const wrapper = mountWorkspace();
    const ws = useWorkspaceStore();

    ws.openView("c1", {
      id: "list:first",
      title: "First",
      kind: "list",
      resourceKind: "missing",
    });
    await nextTick();
    await flushPromises();
    scrollIntoView.mockClear();

    ws.openView("c1", {
      id: "list:second",
      title: "Second",
      kind: "list",
      resourceKind: "missing",
    });
    await nextTick();
    await flushPromises();

    expect(wrapper.get("[data-active-tab='true']").text()).toContain("Second");
    expect(scrollIntoView).toHaveBeenCalledWith({
      block: "nearest",
      inline: "nearest",
    });
  });

  it("bounds long workbench tab labels with a full title", async () => {
    const wrapper = mountWorkspace();
    const ws = useWorkspaceStore();
    const title = "public.github_app_installation_repositories";

    ws.openView("c1", {
      id: "list:long",
      title,
      subtitle: "production / analytics",
      kind: "list",
      resourceKind: "missing",
    });
    await nextTick();
    await flushPromises();

    const tab = wrapper.get(
      "button[title='public.github_app_installation_repositories - production / analytics']",
    );
    expect(tab.classes()).toContain("max-w-60");
    // Named by its visible title and subtitle, so the name always contains them.
    expect(tab.attributes("aria-label")).toBeUndefined();
    expect(tab.classes()).toContain("overflow-hidden");
    expect(tab.get("span").classes()).toContain("min-w-0");
  });

  it("lets the resource tree fill the available sidebar height", () => {
    const wrapper = mountWorkspace();
    const root = wrapper.get(".flex.h-full.min-h-0");
    const shell = root.get("[data-test='resource-sidebar-shell']");
    const sidebar = root.get("[data-test='resource-sidebar']");

    expect(sidebar.classes()).toContain("overflow-hidden");
    expect(shell.attributes("style")).toContain(
      `width: ${DEFAULT_TREE_SIDEBAR_WIDTH}px`,
    );
  });

  it("resizes the resource sidebar in per-connection workspace state", async () => {
    const wrapper = mountWorkspace();
    const ws = useWorkspaceStore();
    const handle = wrapper.get("[data-test='resource-sidebar-resizer']");

    handle.element.dispatchEvent(
      new MouseEvent("pointerdown", { clientX: 100, bubbles: true }),
    );
    window.dispatchEvent(new MouseEvent("pointermove", { clientX: 180 }));
    await nextTick();

    expect(ws.layout("c1").treeSidebarWidth).toBe(
      DEFAULT_TREE_SIDEBAR_WIDTH + 80,
    );
    expect(
      wrapper.get("[data-test='resource-sidebar-shell']").attributes("style"),
    ).toContain(`width: ${DEFAULT_TREE_SIDEBAR_WIDTH + 80}px`);

    window.dispatchEvent(new MouseEvent("pointerup"));
  });

  it("collapses and expands the sidebar using a midpoint threshold", async () => {
    const wrapper = mountWorkspace();
    const ws = useWorkspaceStore();
    const handle = wrapper.get("[data-test='resource-sidebar-resizer']");

    handle.element.dispatchEvent(
      new MouseEvent("pointerdown", { clientX: 300, bubbles: true }),
    );
    window.dispatchEvent(
      new MouseEvent("pointermove", {
        clientX: 300 + MIN_TREE_SIDEBAR_WIDTH - 1 - DEFAULT_TREE_SIDEBAR_WIDTH,
      }),
    );
    await nextTick();

    expect(ws.layout("c1").treeSidebarWidth).toBe(MIN_TREE_SIDEBAR_WIDTH);

    window.dispatchEvent(new MouseEvent("pointermove", { clientX: 100 }));
    await nextTick();

    expect(ws.layout("c1").treeSidebarWidth).toBe(0);
    expect(
      wrapper.get("[data-test='resource-sidebar-shell']").attributes("style"),
    ).toContain("width: 0px");

    window.dispatchEvent(new MouseEvent("pointerup"));

    handle.element.dispatchEvent(
      new MouseEvent("pointerdown", { clientX: 100, bubbles: true }),
    );
    window.dispatchEvent(
      new MouseEvent("pointermove", {
        clientX: 100 + TREE_SIDEBAR_COLLAPSE_THRESHOLD,
      }),
    );
    await nextTick();

    expect(ws.layout("c1").treeSidebarWidth).toBe(0);

    window.dispatchEvent(
      new MouseEvent("pointermove", {
        clientX: 101 + TREE_SIDEBAR_COLLAPSE_THRESHOLD,
      }),
    );
    await nextTick();

    expect(ws.layout("c1").treeSidebarWidth).toBe(MIN_TREE_SIDEBAR_WIDTH);

    window.dispatchEvent(new MouseEvent("pointerup"));
  });

  it("supports keyboard resizing, collapse, and clamping", async () => {
    const wrapper = mountWorkspace();
    const ws = useWorkspaceStore();
    const handle = wrapper.get("[data-test='resource-sidebar-resizer']");

    await handle.trigger("keydown", { key: "ArrowRight" });
    expect(ws.layout("c1").treeSidebarWidth).toBe(
      DEFAULT_TREE_SIDEBAR_WIDTH + 24,
    );

    await handle.trigger("keydown", { key: "End" });
    expect(ws.layout("c1").treeSidebarWidth).toBe(MAX_TREE_SIDEBAR_WIDTH);

    await handle.trigger("keydown", { key: "Home" });
    await handle.trigger("keydown", { key: "ArrowRight" });
    await handle.trigger("keydown", { key: "ArrowLeft" });
    expect(ws.layout("c1").treeSidebarWidth).toBe(MIN_TREE_SIDEBAR_WIDTH);

    await handle.trigger("keydown", { key: "Home" });
    expect(ws.layout("c1").treeSidebarWidth).toBe(0);

    await handle.trigger("keydown", { key: "ArrowRight" });
    expect(ws.layout("c1").treeSidebarWidth).toBe(MIN_TREE_SIDEBAR_WIDTH);
  });

  it("keeps a resource's actionIds out of row actions (rows are selectable only when RowActionIDs is declared)", async () => {
    let captured: Record<string, unknown> | null = null;
    const wrapper = mount(TreeWorkspace, {
      props: {
        connectionId: "c1",
        tree: [],
        resources: [
          {
            kind: "container",
            title: "Containers",
            list: { routeId: "docker.containers.list" },
            columns: [],
            actions: {
              toolbar: ["docker.container.create"],
              detail: ["docker.container.start", "docker.container.stop"],
              selectable: true,
            },
            detail: { header: { title: "x" }, tabs: [] },
          },
        ] as never,
        actions: [],
      },
      global: {
        stubs: {
          AppIcon: true,
          Button: { template: "<button><slot /></button>" },
          ResourceTree: true,
          VueDraggable: { template: "<div><slot /></div>" },
          PanelHost: {
            props: ["config", "source", "connectionId", "actions"],
            template: "<div data-test='table' />",
            created() {
              captured = (this as { config: Record<string, unknown> }).config;
            },
          },
        },
      },
    });
    const ws = useWorkspaceStore();
    ws.openView("c1", {
      id: "list:container",
      title: "Containers",
      kind: "list",
      resourceKind: "container",
    });
    await nextTick();
    await flushPromises();

    expect(captured).toBeTruthy();
    // The table toolbar comes from actions.toolbar; row actions only from
    // actions.row (here empty, so detail actions never leak onto rows).
    expect(captured!.actionIds).toEqual(["docker.container.create"]);
    expect(captured!.rowActionIds).toEqual([]);
    // Selectable still makes the rows selectable (checkboxes) without row actions.
    expect(captured!.selectable).toBe(true);
    wrapper.unmount();
  });

  it("keeps tree navigation expanded and refreshes the active list when connection scope changes", async () => {
    const scope = useScopeStore();
    scope.configure("c1", [{ param: "namespace" }]);
    let treeMounts = 0;
    let treeUnmounts = 0;
    let treeRefreshKey = "";
    let panelMounts = 0;

    mount(TreeWorkspace, {
      props: {
        connectionId: "c1",
        tree: [
          {
            key: "workloads",
            label: "Workloads",
            source: { routeId: "kubernetes.tree.workloads" },
          },
        ],
        resources: [
          {
            kind: "pod",
            title: "Pods",
            list: {
              routeId: "kubernetes.resource.list",
              params: { kind: "pod" },
            },
            columns: [],
            detail: { header: { title: "Pod" }, tabs: [] },
          },
        ] as never,
        actions: [],
      },
      global: {
        stubs: {
          AppIcon: true,
          Button: { template: "<button><slot /></button>" },
          ResourceTree: {
            name: "ResourceTree",
            props: [
              "connectionId",
              "groups",
              "selectedGroup",
              "selectedUid",
              "refreshKey",
            ],
            mounted() {
              treeMounts += 1;
            },
            updated() {
              treeRefreshKey = String(
                (this as { refreshKey?: string }).refreshKey ?? "",
              );
            },
            unmounted() {
              treeUnmounts += 1;
            },
            template: "<div data-test='tree' />",
          },
          VueDraggable: { template: "<div><slot /></div>" },
          PanelHost: {
            name: "PanelHost",
            props: ["panel", "connectionId", "source", "config", "actions"],
            mounted() {
              panelMounts += 1;
            },
            template: "<div data-test='panel-host' />",
          },
        },
      },
    });

    const ws = useWorkspaceStore();
    ws.openView("c1", {
      id: "list:pod",
      title: "Pods",
      kind: "list",
      resourceKind: "pod",
    });
    await nextTick();
    await flushPromises();

    expect(treeMounts).toBe(1);
    expect(panelMounts).toBe(1);

    scope.set("c1", "namespace", "prod");
    await nextTick();
    await flushPromises();

    expect(treeUnmounts).toBe(0);
    expect(treeMounts).toBe(1);
    expect(treeRefreshKey).toBe("namespace=prod");
    expect(panelMounts).toBe(2);
  });

  it("patches the active detail row from matching resource watch events", async () => {
    let onEvent: ((event: ResourceEvent) => void) | undefined;
    let capturedRow: Row | undefined;
    const stopWatch = vi.fn();
    vi.mocked(dataSource.watch).mockImplementation(
      (_connectionId, _source, _ctx, cb) => {
        onEvent = cb;
        return stopWatch;
      },
    );
    const ref = { kind: "container", name: "web", uid: "abc123" };
    const wrapper = mount(TreeWorkspace, {
      props: {
        connectionId: "c1",
        tree: [],
        resources: [
          {
            kind: "container",
            title: "Containers",
            list: { routeId: "docker.containers.list" },
            watch: { routeId: "docker.events.watch" },
            columns: [],
            detail: { header: { statusField: "state" }, tabs: [] },
          },
        ] as never,
        actions: [],
      },
      global: {
        stubs: {
          AppIcon: true,
          Button: { template: "<button><slot /></button>" },
          ResourceTree: true,
          VueDraggable: { template: "<div><slot /></div>" },
          DetailView: {
            props: ["row"],
            mounted() {
              capturedRow = (this as { row: Row }).row;
            },
            updated() {
              capturedRow = (this as { row: Row }).row;
            },
            template: "<div data-test='detail'>{{ row.state }}</div>",
          },
        },
      },
    });
    const ws = useWorkspaceStore();
    ws.openPreviewView("c1", {
      id: "detail:abc123",
      title: "web",
      kind: "detail",
      ref,
      row: { [ROW_REF]: ref, state: "running", status: "running" },
    });
    await nextTick();
    await flushPromises();

    expect(dataSource.watch).toHaveBeenCalledWith(
      "c1",
      { routeId: "docker.events.watch" },
      {
        resource: ref,
        record: expect.objectContaining({ state: "running" }),
      },
      expect.any(Function),
      { onResync: expect.any(Function), onEnded: expect.any(Function) },
    );
    expect(capturedRow?.state).toBe("running");

    onEvent?.({
      type: "updated",
      ref,
      resource: { state: "exited", status: "exited" },
    });
    await nextTick();

    expect(capturedRow?.state).toBe("exited");
    expect(wrapper.get("[data-test='detail']").text()).toBe("exited");

    wrapper.unmount();
    expect(stopWatch).toHaveBeenCalled();
  });

  it("re-reads the open object in place when its watch reopens, keeping the detail mounted", async () => {
    let onResync: (() => void) | undefined;
    vi.mocked(dataSource.watch).mockImplementation(
      (_connectionId, _source, _ctx, _cb, opts) => {
        onResync = opts?.onResync;
        return vi.fn();
      },
    );
    const ref = { kind: "container", name: "web", uid: "abc123" };
    const fetchPage = vi.spyOn(dataSource, "fetchPage").mockResolvedValue({
      items: [{ [ROW_REF]: ref, state: "exited", status: "exited" }],
    } as never);
    let mounts = 0;
    const wrapper = mount(TreeWorkspace, {
      props: {
        connectionId: "c1",
        tree: [],
        resources: [
          {
            kind: "container",
            title: "Containers",
            list: { routeId: "docker.containers.list" },
            watch: { routeId: "docker.events.watch" },
            columns: [],
            detail: { header: { statusField: "state" }, tabs: [] },
          },
        ] as never,
        actions: [],
      },
      global: {
        stubs: {
          AppIcon: true,
          Button: { template: "<button><slot /></button>" },
          ResourceTree: true,
          VueDraggable: { template: "<div><slot /></div>" },
          DetailView: {
            props: ["row"],
            mounted() {
              mounts++;
            },
            template: "<div data-test='detail'>{{ row.state }}</div>",
          },
        },
      },
    });
    useWorkspaceStore().openPreviewView("c1", {
      id: "detail:abc123",
      title: "web",
      kind: "detail",
      ref,
      row: { [ROW_REF]: ref, state: "running", status: "running" },
    });
    await nextTick();
    await flushPromises();
    expect(mounts).toBe(1);

    onResync?.();
    await flushPromises();

    expect(fetchPage).toHaveBeenCalled();
    expect(wrapper.get("[data-test='detail']").text()).toBe("exited");
    expect(wrapper.find("[data-test='detail-refreshing']").exists()).toBe(
      false,
    );
    expect(mounts).toBe(1);
    fetchPage.mockRestore();
    wrapper.unmount();
  });

  it("marks the open object gone when its watch reopens and the list no longer has it", async () => {
    let onResync: (() => void) | undefined;
    vi.mocked(dataSource.watch).mockImplementation(
      (_connectionId, _source, _ctx, _cb, opts) => {
        onResync = opts?.onResync;
        return vi.fn();
      },
    );
    const ref = { kind: "container", name: "web", uid: "abc123" };
    const fetchPage = vi
      .spyOn(dataSource, "fetchPage")
      .mockResolvedValue({ items: [] } as never);
    const wrapper = mount(TreeWorkspace, {
      props: {
        connectionId: "c1",
        tree: [],
        resources: [
          {
            kind: "container",
            title: "Containers",
            list: { routeId: "docker.containers.list" },
            watch: { routeId: "docker.events.watch" },
            columns: [],
            detail: { header: { statusField: "state" }, tabs: [] },
          },
        ] as never,
        actions: [],
      },
      global: {
        stubs: {
          AppIcon: true,
          Button: { template: "<button><slot /></button>" },
          ResourceTree: true,
          VueDraggable: { template: "<div><slot /></div>" },
          DetailView: {
            props: ["row", "gone"],
            template:
              "<div data-test='detail' :data-gone='String(Boolean(gone))'>{{ row.state }}</div>",
          },
        },
      },
    });
    useWorkspaceStore().openPreviewView("c1", {
      id: "detail:abc123",
      title: "web",
      kind: "detail",
      ref,
      row: { [ROW_REF]: ref, state: "running", status: "running" },
    });
    await nextTick();
    await flushPromises();
    expect(wrapper.get("[data-test='detail']").attributes("data-gone")).toBe(
      "false",
    );

    onResync?.();
    await flushPromises();

    const detail = wrapper.get("[data-test='detail']");
    expect(detail.attributes("data-gone")).toBe("true");
    expect(detail.text()).toBe("running");
    fetchPage.mockRestore();
    wrapper.unmount();
  });

  it("refetches a restored detail row before mounting the detail", async () => {
    const ref = { kind: "container", name: "web", uid: "abc123" };
    let resolvePage: (rows: Row[]) => void = () => {};
    const fetchPage = vi.spyOn(dataSource, "fetchPage").mockImplementation(
      () =>
        new Promise((resolve) => {
          resolvePage = (items) => resolve({ items } as never);
        }),
    );
    const ws = useWorkspaceStore();
    ws.hydrate(
      {
        c1: {
          activeViewId: "detail:abc123",
          views: [
            {
              id: "detail:abc123",
              title: "web",
              kind: "detail",
              ref,
              row: { [ROW_REF]: ref, state: "running" },
              listParams: { all: "true" },
            },
          ],
        },
      },
      {},
    );
    const wrapper = mount(TreeWorkspace, {
      props: {
        connectionId: "c1",
        tree: [],
        resources: [
          {
            kind: "container",
            title: "Containers",
            list: { routeId: "docker.containers.list" },
            columns: [],
            detail: { header: { statusField: "state" }, tabs: [] },
          },
        ] as never,
        actions: [],
      },
      global: {
        stubs: {
          AppIcon: true,
          Button: { template: "<button><slot /></button>" },
          ResourceTree: true,
          VueDraggable: { template: "<div><slot /></div>" },
          DetailView: {
            props: ["row"],
            template: "<div data-test='detail'>{{ row.state }}</div>",
          },
        },
      },
    });
    await nextTick();
    expect(wrapper.find("[data-test='detail-refreshing']").exists()).toBe(true);
    expect(wrapper.find("[data-test='detail']").exists()).toBe(false);
    expect(fetchPage).toHaveBeenCalledWith(
      "c1",
      { routeId: "docker.containers.list", params: { all: "true" } },
      { resource: ref },
      { limit: 200, filter: { q: "web" } },
    );

    resolvePage([
      { [ROW_REF]: { ...ref, uid: "other" }, state: "running" },
      { [ROW_REF]: ref, state: "exited" },
    ]);
    await flushPromises();
    expect(wrapper.get("[data-test='detail']").text()).toBe("exited");
    expect(ws.activeView("c1")?.restored).toBe(false);
    wrapper.unmount();
  });

  it("refetches the detail row after an action on a resource without a watch, and not with one", async () => {
    const ref = { kind: "vm", name: "web", uid: "101" };
    for (const watched of [false, true]) {
      setActivePinia(createPinia());
      const fetchPage = vi.spyOn(dataSource, "fetchPage").mockResolvedValue({
        items: [{ [ROW_REF]: ref, state: "stopped" }],
      } as never);
      const wrapper = mount(TreeWorkspace, {
        props: {
          connectionId: "c1",
          tree: [],
          resources: [
            {
              kind: "vm",
              title: "VMs",
              list: { routeId: "x.vms.list" },
              ...(watched ? { watch: { routeId: "x.vms.watch" } } : {}),
              columns: [],
              detail: { header: { statusField: "state" }, tabs: [] },
            },
          ] as never,
          actions: [],
        },
        global: {
          stubs: {
            AppIcon: true,
            Button: { template: "<button><slot /></button>" },
            ResourceTree: true,
            VueDraggable: { template: "<div><slot /></div>" },
            DetailView: {
              props: ["row"],
              emits: ["actionDone"],
              template:
                "<button data-test='done' @click=\"$emit('actionDone', { id: 'x.vm.stop', label: 'Stop' })\">{{ row.state }}</button>",
            },
          },
        },
      });
      useWorkspaceStore().openView("c1", {
        id: "detail:101",
        title: "web",
        kind: "detail",
        ref,
        row: { [ROW_REF]: ref, state: "running" },
      });
      await flushPromises();
      fetchPage.mockClear();
      await wrapper.get("[data-test='done']").trigger("click");
      await flushPromises();
      expect(fetchPage).toHaveBeenCalledTimes(watched ? 0 : 1);
      expect(wrapper.get("[data-test='done']").text()).toBe(
        watched ? "running" : "stopped",
      );
      wrapper.unmount();
      fetchPage.mockRestore();
    }
  });

  it("keeps the newest row when two quick actions' lookups answer out of order", async () => {
    const ref = { kind: "vm", name: "web", uid: "101" };
    const answers: Array<(state: string) => void> = [];
    const fetchPage = vi
      .spyOn(dataSource, "fetchPage")
      .mockImplementation(
        () =>
          new Promise((resolve) =>
            answers.push((state) =>
              resolve({ items: [{ [ROW_REF]: ref, state }] } as never),
            ),
          ),
      );
    const wrapper = mount(TreeWorkspace, {
      props: {
        connectionId: "c1",
        tree: [],
        resources: [
          {
            kind: "vm",
            title: "VMs",
            list: { routeId: "x.vms.list" },
            columns: [],
            detail: { header: { statusField: "state" }, tabs: [] },
          },
        ] as never,
        actions: [],
      },
      global: {
        stubs: {
          AppIcon: true,
          Button: { template: "<button><slot /></button>" },
          ResourceTree: true,
          VueDraggable: { template: "<div><slot /></div>" },
          DetailView: {
            props: ["row"],
            emits: ["actionDone"],
            template:
              "<button data-test='done' @click=\"$emit('actionDone', { id: 'x.vm.op', label: 'Op' })\">{{ row.state }}</button>",
          },
        },
      },
    });
    useWorkspaceStore().openView("c1", {
      id: "detail:101",
      title: "web",
      kind: "detail",
      ref,
      row: { [ROW_REF]: ref, state: "running" },
    });
    await flushPromises();
    answers.length = 0;
    await wrapper.get("[data-test='done']").trigger("click");
    await wrapper.get("[data-test='done']").trigger("click");
    await flushPromises();
    expect(answers).toHaveLength(2);
    answers[1]("paused");
    await flushPromises();
    answers[0]("stopped");
    await flushPromises();
    expect(wrapper.get("[data-test='done']").text()).toBe("paused");
    wrapper.unmount();
    fetchPage.mockRestore();
  });

  it("refreshes the resource tree after a list action completes", async () => {
    let treeRefreshKey = "";
    const wrapper = mount(TreeWorkspace, {
      props: {
        connectionId: "c1",
        tree: [],
        resources: [
          {
            kind: "database",
            title: "Databases",
            list: { routeId: "mysql.databases.list" },
            columns: [],
            actions: { toolbar: ["mysql.database.drop"] },
            detail: { header: { title: "Database" }, tabs: [] },
          },
        ] as never,
        actions: [],
      },
      global: {
        stubs: {
          AppIcon: true,
          Button: { template: "<button><slot /></button>" },
          ResourceTree: {
            name: "ResourceTree",
            props: ["refreshKey"],
            updated() {
              treeRefreshKey = String(
                (this as { refreshKey?: string }).refreshKey ?? "",
              );
            },
            template: "<div data-test='tree' />",
          },
          VueDraggable: { template: "<div><slot /></div>" },
          PanelHost: {
            emits: ["actionDone"],
            template:
              "<button data-test='done' @click=\"$emit('actionDone', { id: 'mysql.database.drop', label: 'Drop' })\">done</button>",
          },
        },
      },
    });
    const ws = useWorkspaceStore();
    ws.openView("c1", {
      id: "list:database",
      title: "Databases",
      kind: "list",
      resourceKind: "database",
    });
    await nextTick();
    await flushPromises();

    await wrapper.get("[data-test='done']").trigger("click");
    await nextTick();

    expect(treeRefreshKey).toBe("1");
    wrapper.unmount();
  });

  it("asks before closing a guarded tab or leaving it for the list", async () => {
    const wrapper = mount(TreeWorkspace, {
      props: {
        connectionId: "c1",
        tree: [],
        resources: [
          {
            kind: "database",
            title: "Databases",
            list: { routeId: "x.databases.list" },
            columns: [],
            detail: { header: { title: "Database" }, tabs: [] },
          },
        ] as never,
        actions: [],
      },
      global: {
        stubs: {
          AppIcon: true,
          Button: { template: "<button><slot /></button>" },
          ResourceTree: true,
          VueDraggable: { template: "<div><slot /></div>" },
          DetailView: {
            emits: ["actionDone"],
            template:
              "<button data-test='done' @click=\"$emit('actionDone', { id: 'x.drop', label: 'Drop', onSuccess: { navigate: 'list' } })\">done</button>",
          },
        },
      },
    });
    const ws = useWorkspaceStore();
    const ref = { kind: "database", name: "shop", uid: "shop" };
    ws.openView("c1", {
      id: "detail:shop",
      title: "shop",
      kind: "detail",
      ref,
      row: { [ROW_REF]: ref },
    });
    await nextTick();
    await flushPromises();
    useCloseGuardsStore().set(
      closeScope("view", "c1", "detail:shop"),
      "g1",
      "The form has unsaved changes.",
    );
    const asked: ConfirmationOptions[] = [];
    const onConfirm = (o: ConfirmationOptions) => void asked.push(o);
    ConfirmationEventBus.on("confirm", onConfirm);

    await wrapper.get('button[aria-label="Close shop"]').trigger("click");
    await nextTick();
    expect(asked).toHaveLength(1);
    expect(asked[0].message).toContain("unsaved changes");
    asked[0].reject?.();
    await flushPromises();
    expect(ws.activeView("c1")?.id).toBe("detail:shop");

    await wrapper.get("[data-test='done']").trigger("click");
    await nextTick();
    expect(asked).toHaveLength(2);
    asked[1].accept?.();
    await flushPromises();
    ConfirmationEventBus.off("confirm", onConfirm);
    expect(ws.view("c1").views.map((v) => v.id)).not.toContain("detail:shop");
    expect(ws.activeView("c1")?.id).toBe("list:database");
    wrapper.unmount();
  });

  it("pins a preview tab on double-click", async () => {
    const wrapper = mountWorkspace();
    const ws = useWorkspaceStore();

    ws.openPreviewView("c1", {
      id: "list:containers",
      title: "Containers",
      kind: "list",
      resourceKind: "missing",
    });
    await nextTick();
    await flushPromises();

    const tab = wrapper.get("[data-active-tab='true']");
    expect(ws.activeView("c1")?.preview).toBe(true);
    expect(tab.attributes("data-preview-tab")).toBe("true");
    expect(tab.attributes("title")).toBe("Containers");
    expect(tab.get(".font-medium").classes()).toContain("italic");

    await tab.trigger("dblclick");

    expect(ws.activeView("c1")?.preview).toBe(false);
    await nextTick();
    const pinnedTab = wrapper.get("[data-active-tab='true']");
    expect(pinnedTab.attributes("data-preview-tab")).toBeUndefined();
    expect(pinnedTab.attributes("title")).toBe("Containers");
    expect(pinnedTab.get(".font-medium").classes()).not.toContain("italic");
  });

  it("keeps a preview tab that holds client state when the next resource opens", async () => {
    const HoldingDetail = defineComponent({
      setup() {
        reportHeldState(
          () => closeScope("view", "c1", "detail:web"),
          () => true,
        );
        return () => h("div");
      },
    });
    const wrapper = mount(TreeWorkspace, {
      props: {
        connectionId: "c1",
        tree: [],
        resources: [
          {
            kind: "container",
            title: "Containers",
            list: { routeId: "x.containers.list" },
            columns: [],
            detail: { header: { title: "Container" }, tabs: [] },
          },
        ] as never,
        actions: [],
      },
      global: {
        stubs: {
          AppIcon: true,
          ResourceTree: true,
          VueDraggable: { template: "<div><slot /></div>" },
          DetailView: HoldingDetail,
        },
      },
    });
    const ws = useWorkspaceStore();
    const web = { kind: "container", name: "web", uid: "web" };
    ws.openPreviewView("c1", {
      id: "detail:web",
      title: "web",
      kind: "detail",
      ref: web,
      row: { ref: web },
    });
    await nextTick();
    await flushPromises();
    expect(
      ws.view("c1").views.find((v) => v.id === "detail:web")?.preview,
    ).toBe(false);

    const db = { kind: "container", name: "db", uid: "db" };
    ws.openPreviewView("c1", {
      id: "detail:db",
      title: "db",
      kind: "detail",
      ref: db,
      row: { ref: db },
    });
    await nextTick();
    expect(ws.view("c1").views.map((v) => v.id)).toEqual(
      expect.arrayContaining(["detail:web", "detail:db"]),
    );
    wrapper.unmount();
  });
});
