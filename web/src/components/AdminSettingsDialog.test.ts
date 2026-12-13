import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { setActivePinia, createPinia } from "pinia";
import { installFetch } from "../test/fetchMock";
import type { PluginProjection } from "../types/projection";
import { Layout } from "../types/projection";
import AdminSettingsDialog from "./AdminSettingsDialog.vue";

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
    const save = [...dialog.querySelectorAll("button")].find((b) =>
      b.textContent?.includes("Save admin settings"),
    )!;
    save.click();
    await flushPromises();

    expect(puts).toEqual([
      { name: "ops-docker", config: { compose_roots: "/srv/stacks" } },
    ]);
    expect(wrapper.emitted("update:visible")?.at(-1)).toEqual([false]);
    wrapper.unmount();
  });
});
