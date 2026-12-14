/* eslint-disable vue/one-component-per-file -- local stubs keep this integration spec readable. */
import { ROW_REF } from "@/types/projection";
import { defineComponent, h, nextTick, onMounted, onUnmounted } from "vue";
import { mount, flushPromises } from "@vue/test-utils";
import { createMemoryHistory, createRouter } from "vue-router";
import { createPinia, setActivePinia } from "pinia";
import {
  describe,
  it,
  expect,
  beforeEach,
  afterEach,
  afterAll,
  vi,
} from "vitest";
import { installFetch } from "../test/fetchMock";
import { channelKey } from "../api/dataSource";
import { closeScope, useCloseGuardsStore } from "../stores/closeGuards";
import { useWorkspaceStore } from "../stores/workspace";
import { useDesktopViewport } from "../test/viewport";
import { useDockStore } from "../stores/dock";
import { useConnectionsStore } from "../stores/connections";
import { useConnectionStatusStore } from "../stores/connectionStatus";
import {
  useStreamChannelsStore,
  type SocketLike,
} from "../stores/streamChannels";
import type { PluginProjection } from "../types/projection";
import { Layout, PanelType, RiskLevel } from "../types/projection";
import ConnectionWorkspace from "./ConnectionWorkspace.vue";

const projection: PluginProjection = {
  apiVersion: 2,
  name: "docker",
  version: "0.1.0",
  title: "Docker",
  description: "Docker test projection",
  icon: { type: "lucide", value: "box" },
  category: {
    key: "containers",
    label: "Containers",
    icon: { type: "lucide", value: "boxes" },
    order: 30,
  },
  config: { groups: [] },
  capabilities: [],
  supportedTransports: ["direct"],
  layout: Layout.SidebarTree,
  tree: [
    {
      key: "containers",
      label: "Containers",
      source: { routeId: "docker.container.tree" },
      resourceKind: "container",
    },
  ],
  resources: [
    {
      kind: "container",
      title: "Containers",
      list: { routeId: "docker.container.list" },
      columns: [],
      detail: { header: {}, tabs: [] },
    },
  ],
  actions: [],
};

const TablePanelStub = defineComponent({
  emits: ["select"],
  setup: () => ({
    snapshotRow: {
      name: "snapshot",
      [ROW_REF]: { kind: "snapshot", name: "100", uid: "snap1" },
    },
    webRow: {
      name: "web",
      [ROW_REF]: { kind: "container", name: "web", uid: "abc" },
    },
  }),
  template: `
    <div>
      <button data-test="unknown" @click="$emit('select', snapshotRow)">unknown</button>
      <button data-test="known" @click="$emit('select', webRow)">known</button>
    </div>
  `,
});

const TabsStub = defineComponent({
  name: "TestTabs",
  props: {
    value: { type: [String, Number], default: "" },
    scrollable: { type: Boolean, default: false },
  },
  emits: ["update:value"],
  template:
    '<div data-test="workspace-tabs" :data-scrollable="scrollable"><slot /></div>',
});

const TabListStub = defineComponent({
  name: "TabList",
  template: '<div data-test="workspace-tab-list"><slot /></div>',
});

const TabStub = defineComponent({
  name: "TestTab",
  props: { value: { type: [String, Number], required: true } },
  template: '<button type="button"><slot /></button>',
});

function openSocket(send: (data: string) => void): SocketLike {
  const listeners = new Map<string, Array<(ev: unknown) => void>>();
  const socket: SocketLike = {
    readyState: 1,
    send,
    close: vi.fn(),
    addEventListener(type, listener) {
      listeners.set(type, [...(listeners.get(type) ?? []), listener]);
      if (type === "open") queueMicrotask(() => listener({}));
    },
  };
  return socket;
}

let requests: Array<{ url: string; init?: RequestInit }>;

function router() {
  return createRouter({
    history: createMemoryHistory(),
    routes: [{ path: "/", component: { template: "<div />" } }],
  });
}

beforeEach(() => {
  setActivePinia(createPinia());
  requests = [];
  installFetch((url, init) => {
    requests.push({ url, init });
    if (url.endsWith("/api/connections")) {
      return {
        body: [
          {
            id: "c1",
            name: "docker",
            protocol: "docker",
            transport: "direct",
          },
        ],
      };
    }
    if (url.endsWith("/api/connections/c1/session")) {
      return {
        body: {
          state: "connected",
          channels: 0,
          streams: 0,
          lastSeen: "2026-05-28T00:00:00Z",
        },
      };
    }
    if (url.endsWith("/api/connection-folders")) return { body: [] };
    if (url.endsWith("/api/plugins/docker")) return { body: projection };
    if (url.endsWith("/api/plugins")) return { body: [] };
    return { status: 404, body: { error: "not found" } };
  });
});

afterEach(() => {
  vi.unstubAllGlobals();
});

// PrimeVue TabList measures its ink bar 150 ms after mounting; let that timer
// run while the DOM environment still exists.
afterAll(() => new Promise((resolve) => setTimeout(resolve, 200)));

describe("ConnectionWorkspace", () => {
  it("centers the workspace loading state", async () => {
    vi.unstubAllGlobals();
    installFetch((url) => {
      if (url.endsWith("/api/connections")) {
        return {
          body: [
            {
              id: "c1",
              name: "docker",
              protocol: "docker",
              transport: "direct",
            },
          ],
        };
      }
      if (url.endsWith("/api/plugins/docker")) return { body: projection };
      if (url.endsWith("/api/plugins")) return { body: [] };
      return { status: 404, body: { error: "not found" } };
    });

    const wrapper = mount(ConnectionWorkspace, {
      attachTo: document.body,
      props: { id: "c1" },
      global: {
        plugins: [router()],
        stubs: {
          AppIcon: true,
          PanelHost: true,
        },
      },
    });

    const loading = wrapper.get('[role="status"]');
    expect(loading.text()).toBe("Loading workspace…");
    expect(loading.classes()).toEqual(
      expect.arrayContaining([
        "flex",
        "h-full",
        "items-center",
        "justify-center",
      ]),
    );
  });

  it("names the plugin without a dangling separator when the transport is unset", async () => {
    vi.unstubAllGlobals();
    installFetch((url) => {
      if (url.endsWith("/api/connections")) {
        return {
          body: [
            { id: "c1", name: "docker", protocol: "docker", transport: "" },
          ],
        };
      }
      if (url.endsWith("/api/connections/c1/session")) {
        return { body: { state: "idle", channels: 0, streams: 0 } };
      }
      if (url.endsWith("/api/connection-folders")) return { body: [] };
      if (url.endsWith("/api/plugins/docker")) return { body: projection };
      if (url.endsWith("/api/plugins")) return { body: [] };
      return { status: 404, body: { error: "not found" } };
    });
    const wrapper = mount(ConnectionWorkspace, {
      attachTo: document.body,
      props: { id: "c1" },
      global: {
        plugins: [router()],
        stubs: { AppIcon: true, PanelHost: true, ResourceTree: true },
      },
    });
    await flushPromises();
    const subtitle = wrapper.get('p[title="Docker"]');
    expect(subtitle.text()).toBe("Docker");
  });

  it("ignores selectable table refs that are not declared resources", async () => {
    const ws = useWorkspaceStore();
    ws.setConnected("c1", true);
    ws.openView("c1", {
      id: "group:containers",
      title: "Containers",
      kind: "list",
      groupKey: "containers",
    });

    const wrapper = mount(ConnectionWorkspace, {
      attachTo: document.body,
      props: { id: "c1" },
      global: {
        plugins: [router()],
        stubs: {
          AppIcon: true,
          DetailView: true,
          ResourceTree: true,
          TablePanel: TablePanelStub,
        },
      },
    });
    await flushPromises();

    await wrapper.get('[data-test="unknown"]').trigger("click");
    expect(ws.view("c1").views.some((v) => v.kind === "detail")).toBe(false);

    await wrapper.get('[data-test="known"]').trigger("click");
    const opened = ws.view("c1").views.find((v) => v.kind === "detail");
    expect(opened?.ref?.kind).toBe("container");
  });

  it("asks before disconnecting with guarded work", async () => {
    const ws = useWorkspaceStore();
    ws.setConnected("c1", true);
    useCloseGuardsStore().set(
      closeScope("dock", "c1", "q1"),
      "g1",
      "The query editor has an open transaction that will be rolled back.",
    );

    const wrapper = mount(ConnectionWorkspace, {
      attachTo: document.body,
      props: { id: "c1" },
      global: {
        plugins: [router()],
        stubs: {
          AppIcon: true,
          DetailView: true,
          ResourceTree: true,
          TablePanel: TablePanelStub,
        },
      },
    });
    await flushPromises();
    const confirm = (
      wrapper.vm as unknown as {
        $confirm: { require: (options: { reject?: () => void }) => void };
      }
    ).$confirm;
    const prompt = vi
      .spyOn(confirm, "require")
      .mockImplementation((options) => options.reject?.());

    await wrapper
      .findAll("button")
      .find((candidate) => candidate.text().includes("Disconnect"))!
      .trigger("click");
    await flushPromises();

    expect(prompt).toHaveBeenCalledWith(
      expect.objectContaining({
        header: "Disconnect with unsaved work?",
        message: expect.stringContaining("open transaction"),
      }),
    );
    expect(ws.isConnected("c1")).toBe(true);
    prompt.mockRestore();
  });

  it("says the agent is offline in words, and drops it when the agent returns", async () => {
    useWorkspaceStore().setConnected("c1", true);
    const wrapper = mount(ConnectionWorkspace, {
      props: { id: "c1" },
      global: {
        plugins: [router()],
        stubs: {
          AppIcon: true,
          DetailView: true,
          ResourceTree: true,
          TablePanel: TablePanelStub,
        },
      },
    });
    await flushPromises();
    const conns = useConnectionsStore();
    expect(wrapper.find('[data-test="agent-offline"]').exists()).toBe(false);

    conns.connections = conns.connections.map((c) => ({
      ...c,
      status: "offline",
    }));
    await flushPromises();
    const pill = wrapper.get('[data-test="agent-offline"]');
    expect(pill.text()).toBe("Agent offline");
    expect(pill.attributes("role")).toBe("status");

    conns.connections = conns.connections.map((c) => ({
      ...c,
      status: undefined,
    }));
    await flushPromises();
    expect(wrapper.find('[data-test="agent-offline"]').exists()).toBe(false);
  });

  it("closes the backend plugin session when disconnecting", async () => {
    const ws = useWorkspaceStore();
    ws.setConnected("c1", true);

    const wrapper = mount(ConnectionWorkspace, {
      attachTo: document.body,
      props: { id: "c1" },
      global: {
        plugins: [router()],
        stubs: {
          AppIcon: true,
          DetailView: true,
          ResourceTree: true,
          TablePanel: TablePanelStub,
        },
      },
    });
    await flushPromises();

    const button = wrapper
      .findAll("button")
      .find((candidate) => candidate.text().includes("Disconnect"));
    expect(button).toBeTruthy();
    await button!.trigger("click");
    await flushPromises();

    expect(ws.isConnected("c1")).toBe(false);
    expect(
      requests.some(
        (request) =>
          request.url.endsWith("/api/connections/c1/session") &&
          request.init?.method === "DELETE",
      ),
    ).toBe(true);
  });

  it("hands a dialog panel the row its action ran on", async () => {
    const ws = useWorkspaceStore();
    ws.setConnected("c1", true);
    const received: unknown[] = [];
    const PanelHostStub = defineComponent({
      props: { record: { type: Object, default: null } },
      setup(props) {
        received.push(props.record);
        return {};
      },
      template: "<div />",
    });
    const wrapper = mount(ConnectionWorkspace, {
      attachTo: document.body,
      props: { id: "c1" },
      global: {
        plugins: [router()],
        stubs: {
          AppIcon: true,
          DetailView: true,
          ResourceTree: true,
          TablePanel: TablePanelStub,
          PanelHost: PanelHostStub,
          Dialog: { template: "<div><slot /></div>" },
        },
      },
    });
    await flushPromises();
    useDockStore().openDialog("c1", {
      id: "edit",
      title: "Edit value",
      panel: PanelType.CodeEditor,
      source: { routeId: "x.value", params: { key: "${record.key}" } },
      record: { key: "greeting" },
    });
    await flushPromises();
    expect(received).toContainEqual({ key: "greeting" });
    wrapper.unmount();
  });

  it("renders manifest header actions in the workspace header when connected", async () => {
    const ws = useWorkspaceStore();
    ws.setConnected("c1", true);

    const withHeader: PluginProjection = {
      ...projection,
      actions: [
        {
          id: "k.shell",
          label: "Cluster Shell",
          icon: { type: "lucide", value: "terminal" },
          routeId: "k.shell",
          method: "GET",
          risk: RiskLevel.Privileged,
          requiresConfirm: false,
          open: "dock",
          panel: "terminal",
          iconOnly: true,
        },
      ],
      headerActions: ["k.shell"],
    };
    vi.unstubAllGlobals();
    installFetch((url) => {
      if (url.endsWith("/api/connections"))
        return {
          body: [
            {
              id: "c1",
              name: "docker",
              protocol: "docker",
              transport: "direct",
            },
          ],
        };
      if (url.endsWith("/api/connections/c1/session"))
        return { body: { state: "connected", channels: 0, streams: 0 } };
      if (url.endsWith("/api/connection-folders")) return { body: [] };
      if (url.endsWith("/api/plugins/docker")) return { body: withHeader };
      if (url.endsWith("/api/plugins")) return { body: [] };
      return { status: 404, body: { error: "not found" } };
    });

    const wrapper = mount(ConnectionWorkspace, {
      attachTo: document.body,
      props: { id: "c1" },
      global: {
        plugins: [router()],
        stubs: {
          AppIcon: true,
          DetailView: true,
          ResourceTree: true,
          TablePanel: TablePanelStub,
        },
      },
    });
    await flushPromises();

    expect(
      wrapper
        .findAll("button")
        .some((b) => b.attributes("aria-label") === "Cluster Shell"),
    ).toBe(true);
    expect(
      wrapper
        .get('[role="toolbar"][aria-label="Connection actions"]')
        .find('[aria-label="Cluster Shell"]')
        .exists(),
    ).toBe(true);
    const session = wrapper.get('[role="toolbar"][aria-label="Connection"]');
    const stops = session
      .findAll(":scope > button")
      .map((b) => b.attributes("tabindex"));
    expect(stops).toContain("0");
    expect(stops.filter((t) => t === "0")).toHaveLength(1);
  });

  it("resolves top-level panel variants against connection config", async () => {
    const ws = useWorkspaceStore();
    ws.setConnected("c1", true);
    vi.unstubAllGlobals();
    installFetch((url) => {
      if (url.endsWith("/api/connections"))
        return {
          body: [
            {
              id: "c1",
              name: "ssh",
              protocol: "ssh",
              transport: "direct",
              config: { log_view: "tail" },
            },
          ],
        };
      if (url.endsWith("/api/connections/c1/session"))
        return { body: { state: "connected", channels: 0, streams: 0 } };
      if (url.endsWith("/api/connection-folders")) return { body: [] };
      if (url.endsWith("/api/plugins/ssh"))
        return {
          body: {
            ...projection,
            name: "ssh",
            title: "SSH",
            layout: Layout.Tabs,
            tabs: [
              {
                key: "terminal",
                label: "Terminal",
                panel: PanelType.Terminal,
                source: { routeId: "ssh.shell" },
                variants: [
                  {
                    panel: PanelType.LogStream,
                    visibleWhen: {
                      allOf: [{ field: "log_view", op: "eq", value: "follow" }],
                    },
                  },
                ],
              },
              { key: "snippets", label: "Snippets", panel: PanelType.Table },
            ],
          },
        };
      if (url.endsWith("/api/plugins")) return { body: [] };
      return { status: 404, body: { error: "not found" } };
    });

    const PanelHostStub = defineComponent({
      props: { panel: { type: String, required: true } },
      template: '<div data-test="panel-host">{{ panel }}</div>',
    });

    const wrapper = mount(ConnectionWorkspace, {
      attachTo: document.body,
      props: { id: "c1" },
      global: {
        plugins: [router()],
        stubs: {
          AppIcon: true,
          PanelHost: PanelHostStub,
          Tabs: TabsStub,
          TabList: TabListStub,
          Tab: TabStub,
        },
      },
    });
    await flushPromises();

    expect(wrapper.text()).toContain("Terminal");
    expect(
      wrapper.findAll("button").filter((b) => b.text() === "Terminal"),
    ).toHaveLength(1);
    expect(ws.view("c1").activeTab).toBe("terminal");
    expect(wrapper.get('[data-test="panel-host"]').text()).toBe(
      PanelType.Terminal,
    );

    const conns = useConnectionsStore();
    conns.connections = conns.connections.map((connection) =>
      connection.id === "c1"
        ? { ...connection, config: { log_view: "follow" } }
        : connection,
    );
    await nextTick();

    expect(wrapper.get('[data-test="panel-host"]').text()).toBe(
      PanelType.LogStream,
    );
  });

  it("sends snippet commands to the first pane of a fresh terminal", async () => {
    const ws = useWorkspaceStore();
    const streams = useStreamChannelsStore();
    ws.setConnected("c1", true);
    ws.open("c1");
    ws.setActiveTab("c1", "snippets");
    const sent = vi.fn();
    const source = { routeId: "ssh.shell", params: { cols: "80", rows: "24" } };
    streams.ensure(`${channelKey("c1", source)}:pane-1`, () =>
      openSocket(sent),
    );
    vi.unstubAllGlobals();
    installFetch((url) => {
      if (url.endsWith("/api/connections"))
        return {
          body: [
            {
              id: "c1",
              name: "ssh",
              protocol: "ssh",
              transport: "direct",
              config: { log_view: "tail" },
            },
          ],
        };
      if (url.endsWith("/api/connections/c1/session"))
        return { body: { state: "connected", channels: 0, streams: 0 } };
      if (url.endsWith("/api/connection-folders")) return { body: [] };
      if (url.endsWith("/api/plugins/ssh"))
        return {
          body: {
            ...projection,
            name: "ssh",
            title: "SSH",
            layout: Layout.Tabs,
            tabs: [
              {
                key: "terminal",
                label: "Terminal",
                panel: PanelType.Terminal,
                source,
              },
              { key: "snippets", label: "Snippets", panel: PanelType.Table },
            ],
          },
        };
      if (url.endsWith("/api/plugins")) return { body: [] };
      return { status: 404, body: { error: "not found" } };
    });
    const PanelHostStub = defineComponent({
      emits: ["actionDone"],
      setup() {
        return {
          action: {
            id: "ssh.snippet.run",
            label: "Run",
            routeId: "ssh.snippet.run",
            risk: RiskLevel.Privileged,
            requiresConfirm: false,
            onSuccess: {
              selectTab: "terminal",
              effects: [
                {
                  type: "terminal_input",
                  terminalInput: {
                    tab: "terminal",
                    resultField: "command",
                    appendNewline: true,
                  },
                },
              ],
            },
          },
        };
      },
      template:
        "<button data-test=\"run\" @click=\"$emit('actionDone', action, { command: 'uptime' })\">run</button>",
    });

    const wrapper = mount(ConnectionWorkspace, {
      attachTo: document.body,
      props: { id: "c1" },
      global: {
        plugins: [router()],
        stubs: {
          AppIcon: true,
          PanelHost: PanelHostStub,
          Tabs: TabsStub,
          TabList: TabListStub,
          Tab: TabStub,
        },
      },
    });
    await flushPromises();
    await wrapper.get('[data-test="run"]').trigger("click");
    await flushPromises();

    expect(ws.view("c1").activeTab).toBe("terminal");
    expect(sent).toHaveBeenCalledWith("uptime\n");
  });

  it("sends snippet commands to the active terminal pane", async () => {
    const ws = useWorkspaceStore();
    const streams = useStreamChannelsStore();
    ws.setConnected("c1", true);
    ws.open("c1");
    ws.setActiveTab("c1", "snippets");
    const sent = vi.fn();
    const source = { routeId: "ssh.shell", params: { cols: "80", rows: "24" } };
    const baseKey = channelKey("c1", source);
    streams.setPreferredTerminalTarget(baseKey, "pane-2");
    streams.ensure(`${baseKey}:pane-2`, () => openSocket(sent));
    vi.unstubAllGlobals();
    installFetch((url) => {
      if (url.endsWith("/api/connections"))
        return {
          body: [
            {
              id: "c1",
              name: "ssh",
              protocol: "ssh",
              transport: "direct",
              config: { log_view: "follow" },
            },
          ],
        };
      if (url.endsWith("/api/connections/c1/session"))
        return { body: { state: "connected", channels: 0, streams: 0 } };
      if (url.endsWith("/api/connection-folders")) return { body: [] };
      if (url.endsWith("/api/plugins/ssh"))
        return {
          body: {
            ...projection,
            name: "ssh",
            title: "SSH",
            layout: Layout.Tabs,
            tabs: [
              {
                key: "terminal",
                label: "Terminal",
                panel: PanelType.Terminal,
                source,
              },
              { key: "snippets", label: "Snippets", panel: PanelType.Table },
            ],
          },
        };
      if (url.endsWith("/api/plugins")) return { body: [] };
      return { status: 404, body: { error: "not found" } };
    });
    const PanelHostStub = defineComponent({
      emits: ["actionDone"],
      setup() {
        return {
          action: {
            id: "ssh.snippet.run",
            label: "Run",
            routeId: "ssh.snippet.run",
            risk: RiskLevel.Privileged,
            requiresConfirm: false,
            onSuccess: {
              selectTab: "terminal",
              effects: [
                {
                  type: "terminal_input",
                  terminalInput: {
                    tab: "terminal",
                    resultField: "command",
                    appendNewline: true,
                  },
                },
              ],
            },
          },
        };
      },
      template:
        "<button data-test=\"run\" @click=\"$emit('actionDone', action, { command: 'df -h' })\">run</button>",
    });

    const wrapper = mount(ConnectionWorkspace, {
      attachTo: document.body,
      props: { id: "c1" },
      global: {
        plugins: [router()],
        stubs: {
          AppIcon: true,
          PanelHost: PanelHostStub,
          Tabs: TabsStub,
          TabList: TabListStub,
          Tab: TabStub,
        },
      },
    });
    await flushPromises();
    await wrapper.get('[data-test="run"]').trigger("click");
    await flushPromises();

    expect(sent).toHaveBeenCalledWith("df -h\n");
  });

  it("opens the backend plugin session before entering the workspace", async () => {
    const ws = useWorkspaceStore();

    const wrapper = mount(ConnectionWorkspace, {
      attachTo: document.body,
      props: { id: "c1" },
      global: {
        plugins: [router()],
        stubs: {
          AppIcon: true,
          DetailView: true,
          ResourceTree: true,
          TablePanel: TablePanelStub,
        },
      },
    });
    await flushPromises();

    const button = wrapper
      .findAll("button")
      .find((candidate) => candidate.text().includes("Connect"));
    expect(button).toBeTruthy();
    await button!.trigger("click");
    await flushPromises();

    expect(ws.isConnected("c1")).toBe(true);
    expect(
      requests.some(
        (request) =>
          request.url.endsWith("/api/connections/c1/session") &&
          request.init?.method === "POST",
      ),
    ).toBe(true);
  });

  it("keeps the connect gate visible when the backend session reports an error", async () => {
    vi.unstubAllGlobals();
    installFetch((url, init) => {
      requests.push({ url, init });
      if (url.endsWith("/api/connections")) {
        return {
          body: [
            {
              id: "c1",
              name: "docker",
              protocol: "docker",
              transport: "direct",
            },
          ],
        };
      }
      if (url.endsWith("/api/connections/c1/session")) {
        return {
          body: {
            state: "error",
            reason: "docker ping failed",
            channels: 0,
            streams: 0,
          },
        };
      }
      if (url.endsWith("/api/connection-folders")) return { body: [] };
      if (url.endsWith("/api/plugins/docker")) return { body: projection };
      if (url.endsWith("/api/plugins")) return { body: [] };
      return { status: 404, body: { error: "not found" } };
    });

    const ws = useWorkspaceStore();
    const live = useConnectionStatusStore();
    const wrapper = mount(ConnectionWorkspace, {
      attachTo: document.body,
      props: { id: "c1" },
      global: {
        plugins: [router()],
        stubs: {
          AppIcon: true,
          DetailView: true,
          ResourceTree: true,
          TablePanel: TablePanelStub,
        },
      },
    });
    await flushPromises();

    const button = wrapper
      .findAll("button")
      .find((candidate) => candidate.text().includes("Connect"));
    expect(button).toBeTruthy();
    await button!.trigger("click");
    await flushPromises();

    expect(ws.isConnected("c1")).toBe(false);
    expect(live.get("c1")).toEqual({
      state: "error",
      reason: "docker ping failed",
    });
    expect(wrapper.find('[role="alert"]').text()).toContain(
      "docker ping failed",
    );
  });

  it("renders every panel as a card in the dashboard layout", async () => {
    const dashboard: PluginProjection = {
      ...projection,
      layout: Layout.Dashboard,
      tree: [],
      resources: [],
      tabs: [
        {
          key: "overview",
          label: "Overview",
          panel: "document",
          source: { routeId: "x.overview" },
        },
        {
          key: "logs",
          label: "Logs",
          panel: "log_stream",
          source: { routeId: "x.logs" },
          span: 2,
        },
      ],
    };
    vi.unstubAllGlobals();
    installFetch((url) => {
      if (url.endsWith("/api/connections")) {
        return {
          body: [
            {
              id: "c1",
              name: "docker",
              protocol: "docker",
              transport: "direct",
            },
          ],
        };
      }
      if (url.endsWith("/api/connections/c1/session"))
        return {
          body: {
            state: "connected",
            channels: 0,
            streams: 0,
            lastSeen: "2026-05-28T00:00:00Z",
          },
        };
      if (url.endsWith("/api/connection-folders")) return { body: [] };
      if (url.endsWith("/api/plugins/docker")) return { body: dashboard };
      if (url.endsWith("/api/plugins")) return { body: [] };
      return { status: 404, body: { error: "not found" } };
    });

    const ws = useWorkspaceStore();
    ws.setConnected("c1", true);

    const wrapper = mount(ConnectionWorkspace, {
      attachTo: document.body,
      props: { id: "c1" },
      global: {
        plugins: [router()],
        stubs: { AppIcon: true, PanelHost: true },
      },
    });
    await flushPromises();

    const cards = wrapper.findAll("section");
    expect(cards).toHaveLength(2);
    expect(wrapper.text()).toContain("Overview");
    expect(wrapper.text()).toContain("Logs");
    // The span=2 panel fills the row.
    expect(cards[1].classes()).toContain("@3xl:col-span-2");
  });

  it("restores the active tab from ?v= and syncs tab switches back to the URL", async () => {
    const tabsProj: PluginProjection = {
      ...projection,
      layout: Layout.Tabs,
      tree: [],
      resources: [],
      tabs: [
        {
          key: "overview",
          label: "Overview",
          panel: "document",
          source: { routeId: "x.o" },
        },
        { key: "keys", label: "Keys", panel: "kv", source: { routeId: "x.k" } },
      ],
    };
    vi.unstubAllGlobals();
    installFetch((url) => {
      if (url.endsWith("/api/connections"))
        return {
          body: [
            {
              id: "c1",
              name: "redis",
              protocol: "docker",
              transport: "direct",
            },
          ],
        };
      if (url.endsWith("/api/connections/c1/session"))
        return { body: { state: "connected", channels: 0, streams: 0 } };
      if (url.endsWith("/api/connection-folders")) return { body: [] };
      if (url.endsWith("/api/plugins/docker")) return { body: tabsProj };
      if (url.endsWith("/api/plugins")) return { body: [] };
      return { status: 404, body: { error: "not found" } };
    });
    const ws = useWorkspaceStore();
    ws.setConnected("c1", true);
    const r = router();
    await r.push("/?v=keys&vc=c1");

    const w = mount(ConnectionWorkspace, {
      attachTo: document.body,
      props: { id: "c1" },
      global: { plugins: [r], stubs: { AppIcon: true, PanelHost: true } },
    });
    await flushPromises();
    // Deep link restored the Keys tab, not the default first tab.
    expect(ws.view("c1").activeTab).toBe("keys");
    // Every tab points at the one rendered (KeepAlive) tab panel.
    const panel = w.get('[role="tabpanel"]');
    for (const tab of w.findAll('[role="tab"]')) {
      expect(tab.attributes("aria-controls")).toBe(panel.attributes("id"));
    }

    ws.setActiveTab("c1", "overview");
    await flushPromises();
    expect(r.currentRoute.value.query.v).toBe("overview");
    expect(r.currentRoute.value.query.vc).toBe("c1");

    // A tab switch uses replace, so Back does NOT step to the previous tab.
    await r.back();
    await flushPromises();
    expect(r.currentRoute.value.query.v).not.toBe("keys");
  });

  it("uses PrimeVue scrollable tabs for manifest tab layouts", async () => {
    const manyTabs: PluginProjection = {
      ...projection,
      layout: Layout.Tabs,
      tree: [],
      resources: [],
      tabs: Array.from({ length: 12 }, (_, index) => ({
        key: `tab-${index}`,
        label: `Long tab ${index + 1}`,
        panel: "document",
        source: { routeId: `x.tab.${index}` },
      })),
    };
    vi.unstubAllGlobals();
    installFetch((url) => {
      if (url.endsWith("/api/connections"))
        return {
          body: [
            {
              id: "c1",
              name: "docker",
              protocol: "docker",
              transport: "direct",
            },
          ],
        };
      if (url.endsWith("/api/connections/c1/session"))
        return { body: { state: "connected", channels: 0, streams: 0 } };
      if (url.endsWith("/api/connection-folders")) return { body: [] };
      if (url.endsWith("/api/plugins/docker")) return { body: manyTabs };
      if (url.endsWith("/api/plugins")) return { body: [] };
      return { status: 404, body: { error: "not found" } };
    });
    const ws = useWorkspaceStore();
    ws.setConnected("c1", true);

    const wrapper = mount(ConnectionWorkspace, {
      attachTo: document.body,
      props: { id: "c1" },
      global: {
        plugins: [router()],
        stubs: {
          AppIcon: true,
          PanelHost: true,
          Tabs: TabsStub,
          TabList: TabListStub,
          Tab: TabStub,
        },
      },
    });
    await flushPromises();

    expect(
      wrapper.get('[data-test="workspace-tabs"]').attributes(),
    ).toMatchObject({
      "data-scrollable": "true",
    });
  });

  it("moves a workspace tab to the side pane and back without a second instance", async () => {
    useDesktopViewport();
    const twoTabs: PluginProjection = {
      ...projection,
      layout: Layout.Tabs,
      tree: [],
      resources: [],
      tabs: [
        {
          key: "terminal",
          label: "Terminal",
          panel: "terminal",
          source: { routeId: "x.shell", method: "WS" },
        },
        {
          key: "files",
          label: "Files",
          panel: "document",
          source: { routeId: "x.files" },
        },
      ],
    };
    vi.unstubAllGlobals();
    installFetch((url) => {
      if (url.endsWith("/api/connections"))
        return {
          body: [
            { id: "c1", name: "box", protocol: "docker", transport: "direct" },
          ],
        };
      if (url.endsWith("/api/connections/c1/session"))
        return { body: { state: "connected", channels: 0, streams: 0 } };
      if (url.endsWith("/api/connection-folders")) return { body: [] };
      if (url.endsWith("/api/plugins/docker")) return { body: twoTabs };
      if (url.endsWith("/api/plugins")) return { body: [] };
      return { status: 404, body: { error: "not found" } };
    });
    useWorkspaceStore().setConnected("c1", true);
    const log: string[] = [];
    const PanelHostStub = defineComponent({
      props: { title: { type: String, default: "" } },
      setup(props) {
        onMounted(() => log.push(`mount:${props.title}`));
        onUnmounted(() => log.push(`unmount:${props.title}`));
        return () => h("div", { "data-panel": props.title }, props.title);
      },
    });
    const wrapper = mount(ConnectionWorkspace, {
      attachTo: document.body,
      props: { id: "c1" },
      global: {
        plugins: [router()],
        stubs: { AppIcon: true, PanelHost: PanelHostStub },
      },
    });
    await flushPromises();
    const pane = (title: string) =>
      document
        .querySelector(`[data-panel="box · ${title}"]`)
        ?.closest("[data-dock-pane], [role=tabpanel]")
        ?.getAttribute("role") ?? "side";

    expect(pane("Terminal")).toBe("tabpanel");
    await wrapper.get('[data-test="tab-to-side"]').trigger("click");
    await flushPromises();
    expect(pane("Terminal")).toBe("side");
    expect(pane("Files")).toBe("tabpanel");
    expect(wrapper.findAll('[role="tab"]').map((t) => t.text())).toEqual([
      "Files",
    ]);
    expect(
      wrapper
        .get('[data-test="side-tab-link-terminal"]')
        .attributes("aria-label"),
    ).toBe("Terminal, open in the side pane");

    await wrapper.get('[data-test="dock-to-bottom"]').trigger("click");
    await flushPromises();
    expect(pane("Terminal")).toBe("tabpanel");
    expect(useDockStore().state("c1").items).toHaveLength(0);
    expect(log.filter((e) => e === "mount:box · Terminal")).toHaveLength(1);
    expect(log).not.toContain("unmount:box · Terminal");
  });

  it("pushes ?v= per opened view and reconstructs it on Back (sidebar_tree)", async () => {
    let pluginFetches = 0;
    vi.unstubAllGlobals();
    installFetch((url) => {
      if (url.endsWith("/api/connections"))
        return {
          body: [
            {
              id: "c1",
              name: "docker",
              protocol: "docker",
              transport: "direct",
            },
          ],
        };
      if (url.endsWith("/api/connections/c1/session"))
        return { body: { state: "connected", channels: 0, streams: 0 } };
      if (url.endsWith("/api/connection-folders")) return { body: [] };
      if (url.endsWith("/api/plugins/docker")) {
        pluginFetches += 1;
        return { body: projection };
      }
      if (url.endsWith("/api/plugins")) return { body: [] };
      return { status: 404, body: { error: "not found" } };
    });
    const ws = useWorkspaceStore();
    ws.setConnected("c1", true);
    const r = router();

    mount(ConnectionWorkspace, {
      attachTo: document.body,
      props: { id: "c1" },
      global: { plugins: [r], stubs: { AppIcon: true, TreeWorkspace: true } },
    });
    await flushPromises();

    ws.openPreviewView("c1", {
      id: "group:containers",
      title: "Containers",
      kind: "list",
      groupKey: "containers",
    });
    await flushPromises();
    expect(r.currentRoute.value.query.v).toBe("group:containers");

    ws.openPreviewView("c1", {
      id: "detail:abc",
      title: "web",
      kind: "detail",
      ref: { kind: "container", uid: "abc", name: "web" },
    });
    await flushPromises();
    expect(r.currentRoute.value.query.v).toBe("detail:container:abc:n=web");

    await r.back();
    await flushPromises();
    expect(r.currentRoute.value.query.v).toBe("group:containers");
    // The replaced preview is reconstructed from the URL and made active.
    expect(ws.activeView("c1")?.id).toBe("group:containers");
    // Navigation never re-fetched the projection (workspace was not remounted).
    expect(pluginFetches).toBe(1);
  });

  it("replaces (no new history) when switching between already-open workbench tabs", async () => {
    vi.unstubAllGlobals();
    installFetch((url) => {
      if (url.endsWith("/api/connections"))
        return {
          body: [
            {
              id: "c1",
              name: "docker",
              protocol: "docker",
              transport: "direct",
            },
          ],
        };
      if (url.endsWith("/api/connections/c1/session"))
        return { body: { state: "connected", channels: 0, streams: 0 } };
      if (url.endsWith("/api/connection-folders")) return { body: [] };
      if (url.endsWith("/api/plugins/docker")) return { body: projection };
      if (url.endsWith("/api/plugins")) return { body: [] };
      return { status: 404, body: { error: "not found" } };
    });
    const ws = useWorkspaceStore();
    ws.setConnected("c1", true);
    const r = router();
    mount(ConnectionWorkspace, {
      attachTo: document.body,
      props: { id: "c1" },
      global: { plugins: [r], stubs: { AppIcon: true, TreeWorkspace: true } },
    });
    await flushPromises();

    // Two views open at once (pinned), each a new resource → each pushed.
    ws.openView("c1", {
      id: "group:containers",
      title: "Containers",
      kind: "list",
      groupKey: "containers",
    });
    await flushPromises();
    ws.openView("c1", {
      id: "detail:abc",
      title: "web",
      kind: "detail",
      ref: { kind: "container", uid: "abc", name: "web" },
    });
    await flushPromises();
    expect(r.currentRoute.value.query.v).toBe("detail:container:abc:n=web");

    // Switching back to the already-open first tab replaces — it does NOT push.
    ws.activateView("c1", "group:containers");
    await flushPromises();
    expect(r.currentRoute.value.query.v).toBe("group:containers");

    // So Back lands on the entry *before* the detail (group), not the detail.
    await r.back();
    await flushPromises();
    expect(r.currentRoute.value.query.v).not.toBe("detail:container:abc:n=web");
  });

  it("renders a single full-bleed panel with no tab bar in the single layout", async () => {
    const single: PluginProjection = {
      ...projection,
      layout: Layout.Single,
      tree: [],
      resources: [],
      tabs: [
        {
          key: "desktop",
          label: "Desktop",
          panel: "remote_desktop",
          source: { routeId: "x.desktop" },
        },
      ],
    };
    vi.unstubAllGlobals();
    installFetch((url) => {
      if (url.endsWith("/api/connections"))
        return {
          body: [
            { id: "c1", name: "vnc", protocol: "docker", transport: "direct" },
          ],
        };
      if (url.endsWith("/api/connections/c1/session"))
        return { body: { state: "connected", channels: 0, streams: 0 } };
      if (url.endsWith("/api/connection-folders")) return { body: [] };
      if (url.endsWith("/api/plugins/docker")) return { body: single };
      if (url.endsWith("/api/plugins")) return { body: [] };
      return { status: 404, body: { error: "not found" } };
    });

    const ws = useWorkspaceStore();
    ws.setConnected("c1", true);

    const wrapper = mount(ConnectionWorkspace, {
      attachTo: document.body,
      props: { id: "c1" },
      global: {
        plugins: [router()],
        stubs: { AppIcon: true, PanelHost: true },
      },
    });
    await flushPromises();

    expect(wrapper.find("panel-host-stub").exists()).toBe(true);
    // No tab bar chrome for a single screen.
    expect(wrapper.find('[role="tablist"]').exists()).toBe(false);
  });
});
