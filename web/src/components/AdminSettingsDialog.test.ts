import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { setActivePinia, createPinia } from "pinia";
import { installFetch } from "../test/fetchMock";
import type { PluginProjection } from "../types/projection";
import { Layout } from "../types/projection";
import AdminSettingsDialog from "./AdminSettingsDialog.vue";

const addToast = vi.hoisted(() => vi.fn());
const confirmRequire = vi.fn();
vi.mock("primevue/useconfirm", () => ({
  useConfirm: () => ({ require: confirmRequire }),
}));

vi.mock("primevue/usetoast", () => ({
  useToast: () => ({ add: addToast, removeGroup: vi.fn() }),
}));

const projection: PluginProjection = {
  apiVersion: 2,
  name: "docker",
  version: "0",
  title: "Docker",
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
        fields: [{ key: "host", label: "Host", type: "text" }],
      },
      {
        name: "Compose",
        fields: [
          {
            key: "compose_roots",
            label: "Compose project roots",
            type: "textarea",
            adminOnly: true,
          },
        ],
      },
    ],
  },
  capabilities: [],
  supportedTransports: ["direct"],
  layout: Layout.Tabs,
};

beforeEach(() => setActivePinia(createPinia()));
afterEach(() => {
  vi.unstubAllGlobals();
  document.body.innerHTML = "";
});

describe("AdminSettingsDialog", () => {
  it("shows only the admin-only settings and saves just them under the connection's name", async () => {
    const puts: Array<Record<string, unknown>> = [];
    installFetch((url, init) => {
      if (url.endsWith("/api/plugins/docker")) return { body: projection };
      if (url.endsWith("/api/connections/c1") && init?.method === "PUT") {
        puts.push(JSON.parse(String(init.body)));
        return { body: { id: "c1", name: "ops-docker", config: {} } };
      }
      if (url.endsWith("/api/connections/c1"))
        return {
          body: {
            id: "c1",
            name: "ops-docker",
            protocol: "docker",
            transport: "direct",
            ownerId: "op",
            config: { compose_roots: "/srv" },
            secrets: {},
            version: 3,
            adminSettingsOnly: true,
          },
        };
      return { body: [] };
    });
    const wrapper = mount(AdminSettingsDialog, {
      props: { visible: true, connectionId: "c1" },
      attachTo: document.body,
    });
    await flushPromises();

    const dialog = document.querySelector('[role="dialog"]')!;
    expect(dialog.textContent).toContain("Admin settings: ops-docker");
    expect(dialog.textContent).toContain("Compose project roots");
    expect(dialog.textContent).not.toContain("Host");
    const area = dialog.querySelector("textarea")!;
    expect(area.value).toBe("/srv");
    expect(area.readOnly).toBe(false);

    area.value = "/srv/stacks";
    area.dispatchEvent(new Event("input"));
    await flushPromises();
    const save = dialog.querySelector<HTMLButtonElement>(
      '[data-test="admin-settings-save"]',
    )!;
    expect(save.closest('[data-pc-section="footer"]')).not.toBeNull();
    save.click();
    await flushPromises();

    expect(puts).toEqual([
      {
        name: "ops-docker",
        config: { compose_roots: "/srv/stacks" },
        version: 3,
      },
    ]);
    expect(wrapper.emitted("update:visible")?.at(-1)).toEqual([false]);
    wrapper.unmount();
  });

  it("keeps the dialog open and offers Reload when the owner saved first", async () => {
    let roots = "/srv";
    installFetch((url, init) => {
      if (url.endsWith("/api/plugins/docker")) return { body: projection };
      if (url.endsWith("/api/connections/c1") && init?.method === "PUT")
        return {
          status: 409,
          body: {
            error:
              "This connection was changed by someone else. Reload to see the latest.",
          },
        };
      if (url.endsWith("/api/connections/c1"))
        return {
          body: {
            id: "c1",
            name: "ops-docker",
            protocol: "docker",
            transport: "direct",
            ownerId: "op",
            config: { compose_roots: roots },
            secrets: {},
            version: 7,
            adminSettingsOnly: true,
          },
        };
      return { body: [] };
    });
    addToast.mockClear();
    const wrapper = mount(AdminSettingsDialog, {
      props: { visible: true, connectionId: "c1" },
      attachTo: document.body,
    });
    await flushPromises();
    document
      .querySelector<HTMLButtonElement>('[data-test="admin-settings-save"]')!
      .click();
    await flushPromises();

    expect(wrapper.emitted("update:visible")).toBeUndefined();
    const stale = addToast.mock.calls
      .map(([m]) => m)
      .find((m) => m.action?.label === "Reload");
    expect(stale?.summary).toBe("Could not save admin settings");

    roots = "/srv/owner";
    confirmRequire.mockClear();
    stale.action.run();
    await flushPromises();
    expect(confirmRequire).toHaveBeenCalledOnce();
    confirmRequire.mock.calls[0]![0].accept();
    await flushPromises();
    expect(document.querySelector("textarea")!.value).toBe("/srv/owner");
    wrapper.unmount();
  });
});
