import { ROW_REF } from "@/types/projection";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { defineComponent, h } from "vue";
import { mount, flushPromises, type VueWrapper } from "@vue/test-utils";
import { setActivePinia, createPinia } from "pinia";
import type { MenuItem } from "primevue/menuitem";
import { installFetch } from "@/test/fetchMock";
import { RiskLevel, type Action, type Row } from "@/types/projection";
import ActionBar from "./ActionBar.vue";
import ResourceContextMenu from "./ResourceContextMenu.vue";
import { useResourceContextMenu } from "./useResourceContextMenu";

interface Call {
  url: string;
  method?: string;
  body?: unknown;
}

const PROXY_LINK = "http://127.0.0.1:8082/__shellcn/proxy-auth?code=x";
let calls: Call[] = [];
let opened: string[] = [];

beforeEach(() => {
  setActivePinia(createPinia());
  calls = [];
  opened = [];
  vi.stubGlobal("open", (url: string) => {
    opened.push(url);
    return null;
  });
  installFetch((url, init) => {
    calls.push({
      url,
      method: init?.method,
      body: init?.body ? JSON.parse(init.body as string) : undefined,
    });
    if (url.endsWith("/proxy-session")) return { body: { url: PROXY_LINK } };
    return {
      body: { ok: true, url: "/api/connections/c1/proxy/containers/web/80/" },
    };
  });
});
afterEach(() => {
  vi.unstubAllGlobals();
  document.body.innerHTML = "";
});

const record: Row = {
  name: "web",
  [ROW_REF]: { kind: "container", name: "web", uid: "c-1", namespace: "ns" },
};
const scope = { host: "h1" };

const openPort: Action = {
  id: "open",
  label: "Open port",
  routeId: "docker.container.open",
  method: "GET",
  risk: RiskLevel.Safe,
  requiresConfirm: false,
  open: "url",
  input: {
    groups: [
      {
        name: "Open",
        fields: [{ key: "port", label: "Port", type: "text", required: true }],
      },
    ],
  },
};
const rename: Action = {
  id: "rename",
  label: "Rename",
  routeId: "docker.container.rename",
  method: "POST",
  risk: RiskLevel.Write,
  requiresConfirm: false,
  body: { id: "${resource.uid}" },
  input: {
    groups: [
      {
        name: "Rename",
        fields: [{ key: "to", label: "New name", type: "text" }],
      },
    ],
  },
};
const restart: Action = {
  id: "restart",
  label: "Restart",
  routeId: "docker.container.restart",
  method: "POST",
  risk: RiskLevel.Write,
  requiresConfirm: false,
};

const MenuHost = defineComponent({
  props: { action: { type: Object as () => Action, required: true } },
  setup(props, { expose }) {
    const menu = useResourceContextMenu({
      connectionId: () => "c1",
      scope: () => scope,
      actions: () => [props.action],
    });
    expose({ items: () => menu.model([record]) });
    return () =>
      h(ResourceContextMenu, {
        connectionId: "c1",
        menu,
        model: menu.model([record]),
      });
  },
});

async function fillAndSubmit(value: string | null): Promise<void> {
  await flushPromises();
  const input = document.body.querySelector(
    '[role="dialog"] input[type="text"], [role="dialog"] input:not([type])',
  ) as HTMLInputElement | null;
  if (value !== null && input) {
    input.value = value;
    input.dispatchEvent(new Event("input", { bubbles: true }));
    await flushPromises();
  }
  const form = document.body.querySelector(
    '[role="dialog"] form',
  ) as HTMLFormElement | null;
  form?.dispatchEvent(new Event("submit", { cancelable: true, bubbles: true }));
  await flushPromises();
}

async function viaBar(action: Action, value: string | null) {
  const w = mount(ActionBar, {
    attachTo: document.body,
    props: { connectionId: "c1", actions: [action], record, scope },
  });
  await w.find("button").trigger("click");
  if (action.input) await fillAndSubmit(value);
  await flushPromises();
  w.unmount();
  return { calls: [...calls], opened: [...opened] };
}

async function viaMenu(action: Action, value: string | null) {
  const w = mount(MenuHost, {
    attachTo: document.body,
    props: { action },
  }) as VueWrapper<InstanceType<typeof MenuHost>>;
  const items = (w.vm as unknown as { items: () => MenuItem[] }).items();
  const item = items.find((i) => i.key === action.id);
  (item?.command as (e: unknown) => void)({});
  if (action.input) await fillAndSubmit(value);
  await flushPromises();
  w.unmount();
  return { calls: [...calls], opened: [...opened] };
}

describe("action bar and row menu share one runner", () => {
  it.each([
    ["an open-url action with a form value", openPort, "8080"],
    ["a POST action with a templated body and a form", rename, "api"],
    ["a direct POST action", restart, null],
  ] as const)("send identical requests for %s", async (_, action, value) => {
    const bar = await viaBar(action, value);
    calls = [];
    opened = [];
    const menu = await viaMenu(action, value);

    expect(bar.calls.length).toBeGreaterThan(0);
    expect(menu).toEqual(bar);
  });

  it("sends the form's port and opens the proxy-origin link from the menu", async () => {
    const menu = await viaMenu(openPort, "8080");
    const get = new URL(menu.calls[0].url, "http://localhost");
    expect(get.searchParams.get("p.port")).toBe("8080");
    expect(get.searchParams.get("p.host")).toBe("h1");
    expect(menu.calls.some((c) => c.url.endsWith("/proxy-session"))).toBe(true);
    expect(menu.opened).toEqual([PROXY_LINK]);
  });
});
