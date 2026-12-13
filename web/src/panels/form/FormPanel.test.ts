import { describe, it, expect, afterEach, beforeEach, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { installFetch } from "@/test/fetchMock";
import { createPinia, setActivePinia } from "pinia";
import FormPanel from "./FormPanel.vue";
import { closeScopeKey } from "../core/closeGuard";
import { closeScope, useCloseGuardsStore } from "@/stores/closeGuards";

afterEach(() => vi.unstubAllGlobals());

describe("FormPanel", () => {
  beforeEach(() => setActivePinia(createPinia()));

  it("submits schema values through the manifest-declared route", async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    installFetch((url, init) => {
      calls.push({ url, init });
      if (init?.method && init.method !== "GET") return { body: { ok: true } };
      return {
        body: {
          groups: [
            {
              name: "Hardware",
              fields: [
                {
                  key: "name",
                  label: "Name",
                  type: "text",
                  required: true,
                  default: "web",
                },
              ],
            },
          ],
        },
      };
    });

    const w = mount(FormPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "proxmox.vm.config", params: { node: "pve1" } },
        resource: { kind: "vm", namespace: "pve1", name: "web", uid: "101" },
        config: {
          submitRouteId: "proxmox.vm.config.update",
          submitMethod: "PATCH",
          params: { node: "${resource.namespace}", vmid: "${resource.uid}" },
          submitLabel: "Apply",
        },
      },
    });
    await flushPromises();

    await w.get("input").setValue("api");
    await w.get("form").trigger("submit");
    await flushPromises();

    const submit = calls.find((c) =>
      c.url.includes("proxmox.vm.config.update"),
    )!;
    expect(submit.url).toContain("p.node=pve1");
    expect(submit.url).toContain("p.vmid=101");
    expect(submit.init?.method).toBe("PATCH");
    expect(JSON.parse(String(submit.init?.body))).toEqual({ name: "api" });
  });

  it("places server field errors and warns before unloading unsaved edits", async () => {
    installFetch((_url, init) => {
      if (init?.method && init.method !== "GET")
        return {
          status: 400,
          body: {
            error: "invalid input",
            fields: [
              { field: "name", path: "name", message: "Name is taken." },
            ],
          },
        };
      return {
        body: {
          groups: [
            {
              name: "Basic",
              fields: [{ key: "name", label: "Name", type: "text" }],
            },
          ],
        },
      };
    });
    const w = mount(FormPanel, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        source: { routeId: "x.config" },
        config: { submitRouteId: "x.config.update" },
      },
    });
    await flushPromises();

    const clean = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(clean);
    expect(clean.defaultPrevented).toBe(false);

    await w.get("input").setValue("api");
    const dirty = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(dirty);
    expect(dirty.defaultPrevented).toBe(true);

    await w.get("form").trigger("submit");
    await flushPromises();
    expect(w.text()).toContain("Name is taken.");
    expect(w.get("input").attributes("aria-invalid")).toBe("true");
    w.unmount();
  });

  it("holds its tab open while edits are unsaved", async () => {
    setActivePinia(createPinia());
    installFetch(() => ({
      body: {
        groups: [
          {
            name: "Basic",
            fields: [{ key: "name", label: "Name", type: "text" }],
          },
        ],
      },
    }));
    const scope = closeScope("dock", "c1", "form");
    const w = mount(FormPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "x.config" },
        config: { submitRouteId: "x.config.update" },
      },
      global: { provide: { [closeScopeKey as symbol]: () => scope } },
    });
    await flushPromises();
    const guards = useCloseGuardsStore();
    expect(guards.isGuarded(scope)).toBe(false);

    await w.get("input").setValue("api");
    await flushPromises();
    expect(guards.reasonsFor(scope)).toEqual(["The form has unsaved changes."]);
    w.unmount();
    expect(guards.isGuarded(scope)).toBe(false);
  });

  it("asks for the typed name before saving through a privileged route", async () => {
    const { useConnectionsStore } = await import("@/stores/connections");
    const store = useConnectionsStore();
    store.connections = [
      {
        id: "c1",
        name: "prod",
        protocol: "acme",
        transport: "direct",
      } as never,
    ];
    store.projections = {
      acme: { privilegedRoutes: ["acme.config.update"] } as never,
    };
    const submitted: string[] = [];
    installFetch((url) => {
      if (url.includes("acme.config.update")) {
        submitted.push(url);
        return { body: {} };
      }
      return {
        body: {
          groups: [
            {
              name: "Basic",
              fields: [{ key: "name", label: "Name", type: "text" }],
            },
          ],
        },
      };
    });
    const w = mount(FormPanel, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        source: { routeId: "acme.config" },
        resource: { kind: "db", name: "orders", uid: "orders" },
        config: { submitRouteId: "acme.config.update" },
      },
    });
    await flushPromises();
    await w.get("input").setValue("api");
    await w.get("form").trigger("submit");
    await flushPromises();
    expect(submitted).toHaveLength(0);
    expect(document.body.textContent).toContain("Save orders");

    const typed = document.body.querySelector(
      '[role="dialog"] input',
    ) as HTMLInputElement;
    typed.value = "orders";
    typed.dispatchEvent(new Event("input"));
    await flushPromises();
    typed.dispatchEvent(
      new KeyboardEvent("keydown", {
        key: "Enter",
        bubbles: true,
        cancelable: true,
      }),
    );
    await flushPromises();
    expect(submitted).toHaveLength(1);
    w.unmount();
  });
});
