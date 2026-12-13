import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { type VueWrapper, mount, flushPromises } from "@vue/test-utils";
import { setActivePinia, createPinia } from "pinia";
import Select from "primevue/select";
import InputText from "primevue/inputtext";
import Button from "primevue/button";
import Tag from "primevue/tag";
import { installFetch } from "../test/fetchMock";
import { useConnectionsStore } from "../stores/connections";
import { useAuthStore } from "../stores/auth";
import { Role } from "../constants/roles";
import ProtocolPicker from "./ProtocolPicker.vue";
import SchemaForm from "../panels/form/SchemaForm.vue";
import ConnectionAiSettings from "./ConnectionAiSettings.vue";
import type { PluginProjection } from "../types/projection";
import { Layout } from "../types/projection";

const routerPush = vi.fn();
const addToast = vi.hoisted(() => vi.fn());

const confirmRequire = vi.fn();
vi.mock("primevue/useconfirm", () => ({
  useConfirm: () => ({ require: confirmRequire }),
}));

vi.mock("primevue/usetoast", () => ({
  useToast: () => ({ add: addToast, removeGroup: vi.fn() }),
}));

vi.mock("vue-router", () => ({
  RouterLink: { template: "<a><slot /></a>" },
  useRouter: () => ({ push: routerPush }),
}));

import ConnectionFormDialog from "./ConnectionFormDialog.vue";

const projection: PluginProjection = {
  apiVersion: 2,
  name: "tester",
  version: "0",
  title: "Tester",
  description: "",
  icon: { type: "lucide", value: "box" },
  category: {
    key: "other",
    label: "Other",
    icon: { type: "lucide", value: "plug" },
    order: 1000,
  },
  config: {
    groups: [
      {
        name: "Basic",
        fields: [
          { key: "host", label: "Host", type: "text", required: true },
          {
            key: "password",
            label: "Password",
            type: "password",
            secret: true,
          },
        ],
      },
    ],
  },
  capabilities: [],
  supportedTransports: ["direct"],
  layout: Layout.Tabs,
};

beforeEach(() => {
  setActivePinia(createPinia());
  routerPush.mockClear();
  addToast.mockClear();
});
afterEach(() => vi.unstubAllGlobals());

// The environment picker is always present; these tests are about the
// transport and recording selects.
function formSelects(wrapper: VueWrapper) {
  return wrapper
    .findAllComponents(Select)
    .filter((s) => s.props("inputId") !== "conn-environment");
}

describe("ConnectionFormDialog", () => {
  it("tests the unsaved connection without saving it and shows the cause", async () => {
    const bodies: Array<Record<string, unknown>> = [];
    let ok = false;
    installFetch((url, init) => {
      if (url.endsWith("/api/plugins/tester")) return { body: projection };
      if (url.endsWith("/api/connections/test")) {
        bodies.push(JSON.parse(String(init?.body)));
        return {
          body: ok
            ? { ok: true, latencyMs: 12 }
            : {
                ok: false,
                cause: "auth",
                message: "password authentication failed",
              },
        };
      }
      return { body: [] };
    });
    const conns = useConnectionsStore();
    conns.plugins = [
      {
        name: "tester",
        title: "Tester",
        icon: { type: "lucide", value: "box" },
        category: projection.category,
      },
    ];
    const wrapper = mount(ConnectionFormDialog, { props: { visible: true } });
    await flushPromises();
    await wrapper
      .findComponent(ProtocolPicker)
      .vm.$emit("update:modelValue", "tester");
    await flushPromises();
    wrapper
      .findComponent(SchemaForm)
      .vm.$emit("update:modelValue", { host: "db.local", password: "pw" });
    await flushPromises();

    const testButton = () =>
      wrapper
        .findAllComponents({ name: "Button" })
        .find((b) => b.text().includes("Test connection"))!;
    await testButton().trigger("click");
    await flushPromises();

    expect(bodies).toHaveLength(1);
    expect(bodies[0]).toMatchObject({
      protocol: "tester",
      transport: "direct",
    });
    const footer = () =>
      document.querySelector('[data-test="connection-test-result"]')
        ?.textContent ?? "";
    expect(footer()).toContain("Authentication failed");

    ok = true;
    await testButton().trigger("click");
    await flushPromises();
    expect(footer()).toContain("Connection succeeded");
    expect(footer()).toContain("12 ms");
    expect(conns.connections).toHaveLength(0);
  });

  it("links admins to the Marketplace from the protocol picker", async () => {
    installFetch(() => ({ body: [] }));
    const auth = useAuthStore();
    auth.user = { id: "u-admin", username: "admin", roles: [Role.Admin] };
    const conns = useConnectionsStore();
    conns.plugins = [
      {
        name: "tester",
        title: "Tester",
        icon: { type: "lucide", value: "box" },
        category: projection.category,
      },
    ];

    const wrapper = mount(ConnectionFormDialog, { props: { visible: true } });
    await flushPromises();

    const button = wrapper
      .findAllComponents(Button)
      .find((candidate) => candidate.text().includes("View more"));
    expect(button).toBeTruthy();

    await button!.trigger("click");
    await flushPromises();

    expect(wrapper.emitted("update:visible")?.[0]).toEqual([false]);
    expect(routerPush).toHaveBeenCalledWith({
      name: "protocols",
      query: { tab: "market" },
    });
  });

  it("renders a plugin's config schema and posts a new connection", async () => {
    let posted: Record<string, unknown> | null = null;
    installFetch((url, init) => {
      if (url.endsWith("/api/plugins/tester")) return { body: projection };
      if (url.endsWith("/api/connections") && init?.method === "POST") {
        posted = JSON.parse(String(init.body));
        return { status: 201, body: { id: "conn-new", name: posted?.name } };
      }
      if (url.endsWith("/api/connections")) return { body: [] };
      return { body: [] };
    });

    const conns = useConnectionsStore();
    conns.plugins = [
      {
        name: "tester",
        title: "Tester",
        icon: { type: "lucide", value: "box" },
        category: projection.category,
      },
    ];

    const wrapper = mount(ConnectionFormDialog, {
      props: { visible: true },
    });
    await flushPromises();

    // Choosing a protocol fetches and renders its config schema.
    await wrapper
      .findComponent(ProtocolPicker)
      .vm.$emit("update:modelValue", "tester");
    await flushPromises();
    const form = wrapper.findComponent(SchemaForm);
    expect(form.exists()).toBe(true);
    expect(form.text()).toContain("Host");

    // Name + a valid config submit through the generic form. (Dialog content is
    // teleported, so drive the components directly rather than DOM selectors.)
    wrapper
      .findAllComponents(InputText)[0]
      .vm.$emit("update:modelValue", "db1");
    await flushPromises();
    form.vm.$emit("submit", { host: "10.0.0.1" });
    await flushPromises();

    expect(posted).toMatchObject({
      name: "db1",
      protocol: "tester",
      config: { host: "10.0.0.1" },
    });
    expect(wrapper.emitted("saved")?.[0][0]).toMatchObject({
      id: "conn-new",
      created: true,
    });
  });

  it("opens straight on a preset protocol's form, and on the picker if it fails", async () => {
    installFetch((url) => {
      if (url.endsWith("/api/plugins/tester")) return { body: projection };
      if (url.endsWith("/api/plugins/broken")) return { status: 500, body: {} };
      return { body: [] };
    });
    const wrapper = mount(ConnectionFormDialog, {
      props: { visible: true, presetProtocol: "tester" },
    });
    await flushPromises();
    expect(wrapper.findComponent(SchemaForm).text()).toContain("Host");
    expect(wrapper.findComponent(ProtocolPicker).exists()).toBe(false);

    await wrapper.setProps({ visible: false });
    await wrapper.setProps({ visible: true, presetProtocol: "broken" });
    await flushPromises();
    expect(wrapper.findComponent(ProtocolPicker).exists()).toBe(true);
  });

  it("puts focus on Name when it opens on a preset protocol", async () => {
    installFetch((url) => {
      if (url.endsWith("/api/plugins/tester")) return { body: projection };
      return { body: [] };
    });
    const wrapper = mount(ConnectionFormDialog, {
      props: { visible: true, presetProtocol: "tester" },
      attachTo: document.body,
    });
    await flushPromises();
    expect(document.activeElement?.id).toBe("conn-name");
    wrapper.unmount();
  });

  it("seeds create config from manifest defaults", async () => {
    let posted: Record<string, unknown> | null = null;
    const withDefaults: PluginProjection = {
      ...projection,
      config: {
        groups: [
          {
            name: "Safety",
            fields: [
              {
                key: "read_only",
                label: "Read-only mode",
                type: "toggle",
                default: true,
              },
            ],
          },
        ],
      },
    };
    installFetch((url, init) => {
      if (url.endsWith("/api/plugins/tester")) return { body: withDefaults };
      if (url.endsWith("/api/connections") && init?.method === "POST") {
        posted = JSON.parse(String(init.body));
        return {
          status: 201,
          body: { id: "conn-default", name: posted?.name },
        };
      }
      return { body: [] };
    });
    const conns = useConnectionsStore();
    conns.plugins = [
      {
        name: "tester",
        title: "Tester",
        icon: { type: "lucide", value: "box" },
        category: projection.category,
      },
    ];

    const wrapper = mount(ConnectionFormDialog, { props: { visible: true } });
    await flushPromises();
    await wrapper
      .findComponent(ProtocolPicker)
      .vm.$emit("update:modelValue", "tester");
    await flushPromises();
    expect(wrapper.findComponent(SchemaForm).props("modelValue")).toMatchObject(
      {
        read_only: true,
      },
    );

    wrapper
      .findAllComponents(InputText)[0]
      .vm.$emit("update:modelValue", "redis");
    await flushPromises();
    wrapper.findComponent(SchemaForm).vm.$emit("submit", { read_only: true });
    await flushPromises();

    expect(posted).toMatchObject({
      config: { read_only: true },
    });
  });

  it("shows recording options only for plugins that declare support", async () => {
    let posted: Record<string, unknown> | null = null;
    const recordable: PluginProjection = {
      ...projection,
      recording: [
        {
          class: "terminal",
          formats: ["asciicast_v2"],
          authoritative: true,
          inputCapture: false,
        },
      ],
    };
    installFetch((url, init) => {
      if (url.endsWith("/api/plugins/tester")) return { body: recordable };
      if (url.endsWith("/api/connections") && init?.method === "POST") {
        posted = JSON.parse(String(init.body));
        return { status: 201, body: { id: "conn-rec", name: posted?.name } };
      }
      return { body: [] };
    });

    const conns = useConnectionsStore();
    conns.plugins = [
      {
        name: "tester",
        title: "Tester",
        icon: { type: "lucide", value: "box" },
        category: projection.category,
      },
    ];

    const wrapper = mount(ConnectionFormDialog, { props: { visible: true } });
    await flushPromises();
    await wrapper
      .findComponent(ProtocolPicker)
      .vm.$emit("update:modelValue", "tester");
    await flushPromises();

    // Dialog content is teleported, so assert via the component tree: the
    // protocol is a card picker (not a Select) and a single transport hides that
    // select, leaving just the one recording-policy select.
    const selects = formSelects(wrapper);
    expect(selects).toHaveLength(1);
    const recordingSelect = selects[selects.length - 1];
    recordingSelect.vm.$emit("update:modelValue", "auto");
    await flushPromises();

    wrapper.findAllComponents(InputText)[0].vm.$emit("update:modelValue", "r1");
    await flushPromises();
    wrapper.findComponent(SchemaForm).vm.$emit("submit", { host: "10.0.0.1" });
    await flushPromises();

    expect(posted).toMatchObject({ recording: { terminal: "auto" } });
  });

  it("omits the recording section when the plugin declares no support", async () => {
    installFetch((url) => {
      if (url.endsWith("/api/plugins/tester")) return { body: projection };
      return { body: [] };
    });
    const conns = useConnectionsStore();
    conns.plugins = [
      {
        name: "tester",
        title: "Tester",
        icon: { type: "lucide", value: "box" },
        category: projection.category,
      },
    ];
    const wrapper = mount(ConnectionFormDialog, { props: { visible: true } });
    await flushPromises();
    await wrapper
      .findComponent(ProtocolPicker)
      .vm.$emit("update:modelValue", "tester");
    await flushPromises();
    // Protocol is a card picker and there's no recording select for an
    // unsupported plugin, so no Select is rendered at all.
    expect(formSelects(wrapper)).toHaveLength(0);
  });

  it("shows the selected transport badge in the protocol header", async () => {
    installFetch((url) => {
      if (url.endsWith("/api/plugins/tester")) return { body: projection };
      return { body: [] };
    });
    const conns = useConnectionsStore();
    conns.plugins = [
      {
        name: "tester",
        title: "Tester",
        icon: { type: "lucide", value: "box" },
        category: projection.category,
      },
    ];

    const wrapper = mount(ConnectionFormDialog, { props: { visible: true } });
    await flushPromises();
    await wrapper
      .findComponent(ProtocolPicker)
      .vm.$emit("update:modelValue", "tester");
    await flushPromises();

    expect(wrapper.findComponent(Tag).props("value")).toBe("Direct");
    expect(wrapper.findComponent(Tag).attributes("aria-label")).toBe(
      "Transport: Direct",
    );
    expect(formSelects(wrapper)).toHaveLength(0);
  });

  it("updates the transport badge when the selector changes", async () => {
    const multiTransport: PluginProjection = {
      ...projection,
      supportedTransports: ["direct", "agent"],
    };
    installFetch((url) => {
      if (url.endsWith("/api/plugins/tester")) return { body: multiTransport };
      return { body: [] };
    });
    const conns = useConnectionsStore();
    conns.plugins = [
      {
        name: "tester",
        title: "Tester",
        icon: { type: "lucide", value: "box" },
        category: projection.category,
      },
    ];

    const wrapper = mount(ConnectionFormDialog, { props: { visible: true } });
    await flushPromises();
    await wrapper
      .findComponent(ProtocolPicker)
      .vm.$emit("update:modelValue", "tester");
    await flushPromises();

    expect(wrapper.findComponent(Tag).props("value")).toBe("Direct");
    expect(wrapper.findComponent(Tag).attributes("aria-label")).toBe(
      "Transport: Direct",
    );

    formSelects(wrapper)[0]!.vm.$emit("update:modelValue", "agent");
    await flushPromises();

    expect(wrapper.findComponent(Tag).props("value")).toBe("Agent");
    expect(wrapper.findComponent(Tag).attributes("aria-label")).toBe(
      "Transport: Agent",
    );
  });

  it("posts connection AI auto-approval settings", async () => {
    let posted: Record<string, unknown> | null = null;
    installFetch((url, init) => {
      if (url.endsWith("/api/plugins/tester")) return { body: projection };
      if (url.endsWith("/api/ai/global")) {
        return { body: { configured: true, usable: true } };
      }
      if (url.endsWith("/api/me/ai/config")) return { body: [] };
      if (url.endsWith("/api/connections") && init?.method === "POST") {
        posted = JSON.parse(String(init.body));
        return { status: 201, body: { id: "conn-ai", name: posted?.name } };
      }
      return { body: [] };
    });
    const conns = useConnectionsStore();
    conns.plugins = [
      {
        name: "tester",
        title: "Tester",
        icon: { type: "lucide", value: "box" },
        category: projection.category,
      },
    ];

    const wrapper = mount(ConnectionFormDialog, { props: { visible: true } });
    await flushPromises();
    await wrapper
      .findComponent(ProtocolPicker)
      .vm.$emit("update:modelValue", "tester");
    await flushPromises();

    const ai = wrapper.findComponent(ConnectionAiSettings);
    ai.vm.$emit("update:mode", "read_write");
    ai.vm.$emit("update:allowDestructive", true);
    ai.vm.$emit("update:autoApprove", true);
    wrapper.findAllComponents(InputText)[0].vm.$emit("update:modelValue", "ai");
    await flushPromises();
    wrapper.findComponent(SchemaForm).vm.$emit("submit", { host: "10.0.0.1" });
    await flushPromises();

    expect(posted).toMatchObject({
      aiMode: "read_write",
      aiAllowDestructive: true,
      aiAutoApprove: true,
    });
  });

  it("passes transport context into the manifest schema", async () => {
    let posted: Record<string, unknown> | null = null;
    const contextual: PluginProjection = {
      ...projection,
      supportedTransports: ["direct", "agent"],
      config: {
        groups: [
          {
            name: "Endpoint",
            fields: [
              {
                key: "endpoint",
                label: "Endpoint",
                type: "text",
                required: true,
                visibleWhen: {
                  allOf: [{ field: "$transport", op: "eq", value: "direct" }],
                },
              },
            ],
          },
        ],
      },
    };
    installFetch((url, init) => {
      if (url.endsWith("/api/plugins/tester")) return { body: contextual };
      if (url.endsWith("/api/connections") && init?.method === "POST") {
        posted = JSON.parse(String(init.body));
        return { status: 201, body: { id: "conn-agent", name: posted?.name } };
      }
      return { body: [] };
    });
    const conns = useConnectionsStore();
    conns.plugins = [
      {
        name: "tester",
        title: "Tester",
        icon: { type: "lucide", value: "box" },
        category: projection.category,
      },
    ];

    const wrapper = mount(ConnectionFormDialog, { props: { visible: true } });
    await flushPromises();
    await wrapper
      .findComponent(ProtocolPicker)
      .vm.$emit("update:modelValue", "tester");
    await flushPromises();

    const form = wrapper.findComponent(SchemaForm);
    expect(form.text()).toContain("Endpoint");
    formSelects(wrapper)[0]!.vm.$emit("update:modelValue", "agent");
    await flushPromises();
    expect(form.text()).not.toContain("Endpoint");

    wrapper.findAllComponents(InputText)[0].vm.$emit("update:modelValue", "a1");
    await flushPromises();
    wrapper.findComponent(SchemaForm).vm.$emit("submit", {});
    await flushPromises();

    expect(posted).toMatchObject({
      transport: "agent",
      config: {},
    });
  });

  it("preserves unreadable credential refs when editing a shared connection", async () => {
    let updated: Record<string, unknown> | null = null;
    const withCredential: PluginProjection = {
      ...projection,
      config: {
        groups: [
          {
            name: "Basic",
            fields: [
              { key: "host", label: "Host", type: "text", required: true },
              {
                key: "credential_id",
                label: "Credential",
                type: "credential_ref",
                required: true,
                credential: { kind: "ssh_password", protocols: ["tester"] },
              },
            ],
          },
        ],
      },
    };
    installFetch((url, init) => {
      if (url.endsWith("/api/connections/c1") && init?.method === "PUT") {
        updated = JSON.parse(String(init.body));
        return { body: { id: "c1", name: "shared" } };
      }
      if (url.endsWith("/api/connections/c1")) {
        return {
          body: {
            id: "c1",
            name: "shared",
            protocol: "tester",
            transport: "direct",
            config: { host: "10.0.0.1" },
            secrets: {},
            credentials: {
              credential_id: { state: "set", readable: false },
            },
          },
        };
      }
      if (url.endsWith("/api/plugins/tester")) return { body: withCredential };
      if (url.includes("/api/credentials")) return { body: [] };
      return { body: [] };
    });

    const conns = useConnectionsStore();
    conns.plugins = [
      {
        name: "tester",
        title: "Tester",
        icon: { type: "lucide", value: "box" },
        category: projection.category,
      },
    ];

    const wrapper = mount(ConnectionFormDialog, {
      props: { visible: true, connectionId: "c1" },
    });
    await flushPromises();

    const form = wrapper.findComponent(SchemaForm);
    form.vm.$emit(
      "submit",
      { host: "10.0.0.2" },
      { preserveCredentials: ["credential_id"] },
    );
    await flushPromises();

    expect(updated).toMatchObject({
      config: { host: "10.0.0.2" },
      preserveCredentials: ["credential_id"],
    });
  });

  it("sends the loaded version and, when someone else saved first, keeps the form and offers Reload", async () => {
    const puts: Array<Record<string, unknown>> = [];
    let version = 4;
    let host = "10.0.0.1";
    installFetch((url, init) => {
      if (url.endsWith("/api/connections/c3") && init?.method === "PUT") {
        puts.push(JSON.parse(String(init.body)));
        return {
          status: 409,
          body: {
            error:
              "This connection was changed by someone else. Reload to see the latest.",
          },
        };
      }
      if (url.endsWith("/api/connections/c3")) {
        return {
          body: {
            id: "c3",
            name: "web",
            protocol: "tester",
            transport: "direct",
            config: { host },
            secrets: {},
            version,
          },
        };
      }
      if (url.endsWith("/api/plugins/tester")) return { body: projection };
      return { body: [] };
    });
    const wrapper = mount(ConnectionFormDialog, {
      props: { visible: true, connectionId: "c3" },
    });
    await flushPromises();

    wrapper.findComponent(SchemaForm).vm.$emit("submit", { host: "10.0.0.9" });
    await flushPromises();

    expect(puts[0]).toMatchObject({ version: 4 });
    expect(wrapper.emitted("saved")).toBeUndefined();
    expect(wrapper.emitted("update:visible")).toBeUndefined();
    const stale = addToast.mock.calls
      .map(([m]) => m)
      .find((m) => m.action?.label === "Reload");
    expect(stale).toMatchObject({
      severity: "error",
      detail:
        "This connection was changed by someone else. Reload to see the latest.",
    });

    version = 5;
    host = "10.0.0.5";
    confirmRequire.mockClear();
    stale.action.run();
    await flushPromises();
    const ask = confirmRequire.mock.calls[0]![0];
    expect(ask.message).toContain("discards the edits you made here");
    ask.reject();
    await flushPromises();
    expect(wrapper.findComponent(SchemaForm).props("modelValue")).toMatchObject(
      { host: "10.0.0.1" },
    );
    ask.accept();
    await flushPromises();
    expect(wrapper.findComponent(SchemaForm).props("modelValue")).toMatchObject(
      { host: "10.0.0.5" },
    );
    wrapper.findComponent(SchemaForm).vm.$emit("submit", { host: "10.0.0.9" });
    await flushPromises();
    expect(puts[1]).toMatchObject({ version: 5 });
  });

  it("says which admin settings a save cleared for the new target", async () => {
    installFetch((url, init) => {
      if (url.endsWith("/api/connections/c3") && init?.method === "PUT")
        return {
          body: {
            id: "c3",
            name: "web",
            protocol: "tester",
            transport: "direct",
            config: { host: "10.0.0.9" },
            secrets: {},
            version: 2,
            adminSettingsCleared: ["Compose project roots", "Root pins"],
          },
        };
      if (url.endsWith("/api/connections/c3"))
        return {
          body: {
            id: "c3",
            name: "web",
            protocol: "tester",
            transport: "direct",
            config: { host: "10.0.0.1" },
            secrets: {},
            version: 1,
          },
        };
      if (url.endsWith("/api/plugins/tester")) return { body: projection };
      return { body: [] };
    });
    const wrapper = mount(ConnectionFormDialog, {
      props: { visible: true, connectionId: "c3" },
    });
    await flushPromises();
    addToast.mockClear();
    wrapper.findComponent(SchemaForm).vm.$emit("submit", { host: "10.0.0.9" });
    await flushPromises();
    const warned = addToast.mock.calls
      .map(([m]) => m)
      .find((m) => m.summary === "Admin settings cleared");
    expect(warned?.severity).toBe("warn");
    expect(warned?.detail).toContain("Compose project roots, Root pins");
  });

  it("merges manifest defaults into edit config without overwriting stored values", async () => {
    const withDefaults: PluginProjection = {
      ...projection,
      config: {
        groups: [
          {
            name: "Safety",
            fields: [
              {
                key: "read_only",
                label: "Read-only mode",
                type: "toggle",
                default: true,
              },
              {
                key: "require_confirm",
                label: "Confirm writes",
                type: "toggle",
                default: true,
              },
            ],
          },
        ],
      },
    };
    installFetch((url) => {
      if (url.endsWith("/api/connections/c2")) {
        return {
          body: {
            id: "c2",
            name: "redis",
            protocol: "tester",
            transport: "direct",
            config: { read_only: false },
            secrets: {},
          },
        };
      }
      if (url.endsWith("/api/plugins/tester")) return { body: withDefaults };
      return { body: [] };
    });
    const conns = useConnectionsStore();
    conns.plugins = [
      {
        name: "tester",
        title: "Tester",
        icon: { type: "lucide", value: "box" },
        category: projection.category,
      },
    ];

    const wrapper = mount(ConnectionFormDialog, {
      props: { visible: true, connectionId: "c2" },
    });
    await flushPromises();

    const form = wrapper.findComponent(SchemaForm);
    expect(form.props("modelValue")).toMatchObject({
      read_only: false,
      require_confirm: true,
    });
  });
});
