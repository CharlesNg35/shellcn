import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import ConfirmationEventBus from "primevue/confirmationeventbus";
import ToastEventBus from "primevue/toasteventbus";
import type { ConfirmationOptions } from "primevue/confirmationoptions";
import { mount, flushPromises } from "@vue/test-utils";
import { setActivePinia, createPinia } from "pinia";
import Dialog from "primevue/dialog";
import { installFetch } from "@/test/fetchMock";
import { CONFIRM_HEADER } from "@/api/dataSource";
import { useDockStore } from "@/stores/dock";
import { useConnectionStatusStore } from "@/stores/connectionStatus";
import { ConnectionSessionState } from "@/api/connectionSession";
import ActionBar from "./ActionBar.vue";
import BulkResultDialog from "./BulkResultDialog.vue";
import { bulkResult, lastBulkResult } from "./bulkResult";
import LastBulkResultButton from "./LastBulkResultButton.vue";
import { RiskLevel, type Action } from "@/types/projection";

const stop: Action = {
  id: "stop",
  label: "Stop",
  routeId: "docker.container.stop",
  method: "POST",
  risk: RiskLevel.Destructive,
  requiresConfirm: true,
  confirmText: "Really stop it?",
};
const snapshot: Action = {
  id: "snap",
  label: "Snapshot",
  routeId: "vm.snapshot",
  method: "POST",
  risk: RiskLevel.Write,
  requiresConfirm: false,
  input: {
    groups: [
      {
        name: "Snapshot",
        fields: [{ key: "name", label: "Name", type: "text", required: true }],
      },
    ],
  },
};

let posted: {
  url: string;
  body?: unknown;
  method?: string;
  confirm?: string | null;
}[] = [];
let opened: string[] = [];
beforeEach(() => {
  setActivePinia(createPinia());
  posted = [];
  opened = [];
  vi.stubGlobal("open", (url: string) => {
    opened.push(url);
    return null;
  });
  installFetch((url, init) => {
    const confirm = new Headers(init?.headers).get(CONFIRM_HEADER);
    posted.push({
      url,
      method: init?.method,
      body: init?.body ? JSON.parse(init.body as string) : undefined,
      confirm,
    });
    // The gateway holds the critical database routes until they carry the
    // phrase it derives from the call: here, the database name.
    if (url.includes("pg.database.") && confirm !== "sales")
      return {
        status: 428,
        body: {
          error: "confirmation required",
          confirmation: {
            expected: "sales",
            action: "Drop database",
            targets: ["sales"],
          },
        },
      };
    return { body: { ok: true, url: "/proxy/opened/" } };
  });
});
afterEach(() => vi.unstubAllGlobals());

function dialogButton(text: string): HTMLButtonElement | undefined {
  return [...document.body.querySelectorAll('[role="dialog"] button')].find(
    (b) => b.textContent?.trim() === text,
  ) as HTMLButtonElement | undefined;
}

function bodyButton(text: string): HTMLButtonElement | undefined {
  return [...document.body.querySelectorAll("button")].find(
    (b) => b.textContent?.trim() === text,
  ) as HTMLButtonElement | undefined;
}

describe("ActionBar", () => {
  it("renders action buttons with the preset's small size and risk tone", () => {
    const w = mount(ActionBar, {
      props: {
        connectionId: "c1",
        actions: [stop],
      },
    });

    const button = w.get("button");
    expect(button.classes()).toContain("text-xs");
    expect(button.classes()).toContain("px-2.5");
    expect(button.attributes("data-p-severity")).toBe("danger");
  });

  it("uses the bounded dialog root for action forms", () => {
    const w = mount(ActionBar, {
      props: {
        connectionId: "c1",
        actions: [snapshot],
      },
    });
    const pt = w.findComponent(Dialog).props("pt") as { root: string };
    expect(pt.root).toContain("max-w-2xl");
    expect(pt.root).toContain("max-h-[calc(100dvh-2rem)]");
    expect(pt.root).toContain("flex-col");
    w.unmount();
  });

  it("gates a destructive action behind a confirm dialog", async () => {
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [stop],
        resource: { kind: "container", name: "x", uid: "c-1" },
      },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    // PrimeVue Dialog teleports to body.
    expect(document.body.textContent).toContain("Really stop it?");
    expect(posted).toHaveLength(0); // not yet run

    dialogButton("Stop")!.click();
    await flushPromises();
    expect(posted).toHaveLength(1);
    const url = new URL(posted[0].url, "http://localhost");
    expect(url.searchParams.get("p.uid")).toBe("c-1");
    expect(url.searchParams.get("p.name")).toBe("x");
    expect(w.emitted("done")).toBeTruthy();
    w.unmount();
  });

  it("submits an action form on Enter in its text input", async () => {
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: { connectionId: "c1", actions: [snapshot] },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    const input = document.body.querySelector(
      '[role="dialog"] input',
    ) as HTMLInputElement;
    input.value = "nightly";
    input.dispatchEvent(new Event("input"));
    await flushPromises();
    input.dispatchEvent(
      new KeyboardEvent("keydown", {
        key: "Enter",
        bubbles: true,
        cancelable: true,
      }),
    );
    await flushPromises();
    expect(posted).toHaveLength(1);
    expect(posted[0].body).toEqual({ name: "nightly" });
    expect(input.hasAttribute("autofocus")).toBe(true);
    w.unmount();
  });

  it("renders an input form for an action with input and submits the body", async () => {
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [snapshot],
        resource: { kind: "vm", name: "v", uid: "101" },
      },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    const input = document.body.querySelector("input") as HTMLInputElement;
    input.value = "nightly";
    input.dispatchEvent(new Event("input"));
    (document.body.querySelector("form") as HTMLFormElement).dispatchEvent(
      new Event("submit", { cancelable: true, bubbles: true }),
    );
    await flushPromises();
    expect(posted).toHaveLength(1);
    expect((posted[0].body as { name: string }).name).toBe("nightly");
    w.unmount();
  });

  it("routes an open=dock action into the dock store instead of running it", async () => {
    const dockAction: Action = {
      id: "logs",
      label: "Logs in dock",
      routeId: "docker.container.logs",
      method: "WS",
      risk: RiskLevel.Safe,
      requiresConfirm: false,
      open: "dock",
      panel: "log_stream",
      params: { id: "${resource.uid}" },
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [dockAction],
        resource: { kind: "container", name: "web", uid: "c-9" },
      },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    const dock = useDockStore();
    const items = dock.state("c1").items;
    expect(posted).toHaveLength(0); // the route is NOT executed
    expect(items).toHaveLength(1);
    expect(items[0].panel).toBe("log_stream");
    expect(items[0].source.routeId).toBe("docker.container.logs");
    w.unmount();
  });

  it("asks for a prompt-input panel's form and passes it as source params", async () => {
    const pull: Action = {
      id: "image.pull",
      label: "Pull image",
      routeId: "engine.image.pull",
      method: "WS",
      risk: RiskLevel.Write,
      requiresConfirm: false,
      open: "dock",
      panel: "task_progress",
      promptInput: true,
      input: {
        groups: [
          {
            name: "Image",
            fields: [
              { key: "image", label: "Image", type: "text", required: true },
            ],
          },
        ],
      },
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: { connectionId: "c1", actions: [pull] },
    });
    const dock = useDockStore();
    await w.find("button").trigger("click");
    await flushPromises();
    expect(dock.state("c1").items).toHaveLength(0);
    const input = document.body.querySelector(
      '[role="dialog"] input',
    ) as HTMLInputElement;
    input.value = "alpine:3.20";
    input.dispatchEvent(new Event("input"));
    await flushPromises();
    input.dispatchEvent(
      new KeyboardEvent("keydown", {
        key: "Enter",
        bubbles: true,
        cancelable: true,
      }),
    );
    await flushPromises();
    const items = dock.state("c1").items;
    expect(items).toHaveLength(1);
    expect(items[0].panel).toBe("task_progress");
    expect(items[0].source.params).toMatchObject({ image: "alpine:3.20" });
    expect(posted).toHaveLength(0);
    w.unmount();
  });

  it("asks before opening a confirm-gated dock panel", async () => {
    const shell: Action = {
      id: "engine.shell",
      label: "Docker Shell",
      routeId: "docker.engine.shell",
      method: "WS",
      risk: RiskLevel.Privileged,
      requiresConfirm: true,
      confirmText: "Open a Docker shell with access to the Docker daemon?",
      open: "dock",
      panel: "terminal",
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: { connectionId: "c1", actions: [shell] },
    });
    const dock = useDockStore();
    await w.find("button").trigger("click");
    await flushPromises();
    expect(document.body.textContent).toContain(
      "Open a Docker shell with access to the Docker daemon?",
    );
    expect(dock.state("c1").items).toHaveLength(0);

    dialogButton("Docker Shell")!.click();
    await flushPromises();
    const items = dock.state("c1").items;
    expect(items).toHaveLength(1);
    expect(items[0].requiresConfirm).toBe(true);
    expect(posted).toHaveLength(0);
    w.unmount();
  });

  it("needs the typed name once before opening a critical panel", async () => {
    const rootConsole: Action = {
      id: "vm.console",
      label: "Root console",
      routeId: "pve.vm.console",
      method: "WS",
      risk: RiskLevel.Destructive,
      critical: true,
      requiresConfirm: false,
      open: "dock",
      panel: "terminal",
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [rootConsole],
        resource: { kind: "vm", name: "db01", uid: "101" },
      },
    });
    const dock = useDockStore();
    await w.find("button").trigger("click");
    await flushPromises();
    expect(dock.state("c1").items).toHaveLength(0);
    expect(dialogButton("Root console")!.disabled).toBe(true);
    const typed = document.body.querySelector(
      '[role="dialog"] input',
    ) as HTMLInputElement;
    typed.value = "db01";
    typed.dispatchEvent(new Event("input"));
    await flushPromises();
    dialogButton("Root console")!.click();
    await flushPromises();
    const items = dock.state("c1").items;
    expect(items).toHaveLength(1);
    expect(items[0].requiresConfirm).toBe(true);
    expect(items[0].critical).toBe(true);
    expect(document.body.querySelectorAll('[role="dialog"]')).toHaveLength(1);
    w.unmount();
  });

  it("routes an open=dialog action into the dock dialog slot", async () => {
    const dialogAction: Action = {
      id: "peek",
      label: "Peek logs",
      routeId: "docker.container.logs",
      method: "WS",
      risk: RiskLevel.Safe,
      requiresConfirm: false,
      open: "dialog",
      panel: "log_stream",
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [dialogAction],
        resource: { kind: "container", name: "web", uid: "c-9" },
      },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    const dock = useDockStore();
    expect(posted).toHaveLength(0);
    expect(dock.state("c1").dialog?.panel).toBe("log_stream");
    w.unmount();
  });

  it("titles a dialog opened on a plain row with the action's target", async () => {
    const reveal: Action = {
      id: "reveal",
      label: "Reveal value",
      routeId: "x.reveal",
      method: "GET",
      risk: RiskLevel.Privileged,
      requiresConfirm: false,
      open: "dialog",
      panel: "code_editor",
      target: "${record.key} in ${record.name}",
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [reveal],
        record: { key: "password", name: "app-secret" },
      },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    expect(useDockStore().state("c1").dialog?.title).toBe(
      "password in app-secret · Reveal value",
    );
    w.unmount();
  });

  it("disables an action whose enabledWhen fails against the record (and runs it when it passes)", async () => {
    const start: Action = {
      id: "start",
      label: "Start",
      routeId: "docker.container.start",
      method: "POST",
      risk: RiskLevel.Write,
      requiresConfirm: false,
      params: { id: "${resource.uid}" },
      enabledWhen: { allOf: [{ field: "state", op: "eq", value: "exited" }] },
    };
    const resource = { kind: "container", name: "web", uid: "c-1" };

    const running = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [start],
        resource,
        record: { state: "running" },
      },
    });
    const btn = running.find("button").element as HTMLButtonElement;
    expect(btn.disabled).toBe(true);
    await running.find("button").trigger("click");
    await flushPromises();
    expect(posted).toHaveLength(0); // disabled — never executed
    running.unmount();

    const stopped = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [start],
        resource,
        record: { state: "exited" },
      },
    });
    expect((stopped.find("button").element as HTMLButtonElement).disabled).toBe(
      false,
    );
    await stopped.find("button").trigger("click");
    await flushPromises();
    expect(posted).toHaveLength(1);
    stopped.unmount();
  });

  it("hides an action whose route the session blocks", () => {
    useConnectionStatusStore().applySession("c1", {
      state: ConnectionSessionState.Connected,
      blockedRoutes: { "vm.start": "This connection is read-only." },
    } as never);
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [
          {
            id: "clone",
            label: "Clone",
            routeId: "vm.clone",
            risk: RiskLevel.Safe,
            requiresConfirm: false,
          },
          {
            id: "start",
            label: "Start",
            routeId: "vm.start",
            risk: RiskLevel.Write,
            requiresConfirm: false,
          },
        ],
      },
    });
    expect(bodyButton("Clone")).toBeTruthy();
    expect(bodyButton("Start")).toBeUndefined();
    w.unmount();
  });

  it("hides an action whose visibleWhen fails against the record", () => {
    const clone: Action = {
      id: "clone",
      label: "Clone",
      routeId: "vm.clone",
      risk: RiskLevel.Write,
      requiresConfirm: false,
    };
    const start: Action = {
      id: "start",
      label: "Start",
      routeId: "vm.start",
      risk: RiskLevel.Write,
      requiresConfirm: false,
      visibleWhen: {
        allOf: [{ field: "template", op: "neq", value: true }],
      },
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [clone, start],
        record: { template: true },
      },
    });
    expect(bodyButton("Clone")).toBeTruthy();
    expect(bodyButton("Start")).toBeUndefined();
    w.unmount();
  });

  it("hides a row action requiring a non-empty field when the field is missing", () => {
    const deleteRow: Action = {
      id: "postgresql.table.row.delete",
      label: "Delete row",
      routeId: "postgresql.table.row.delete",
      risk: RiskLevel.Destructive,
      requiresConfirm: true,
      visibleWhen: { allOf: [{ field: "_key", op: "notEmpty" }] },
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [deleteRow],
        record: { name: "keyless" },
      },
    });

    expect(bodyButton("Delete row")).toBeUndefined();
    w.unmount();
  });

  it("clusters same-group actions into one dropdown and keeps ungrouped ones as buttons", () => {
    const grouped: Action[] = [
      {
        id: "open",
        label: "Open",
        routeId: "r.open",
        risk: RiskLevel.Safe,
        requiresConfirm: false,
      },
      {
        id: "start",
        label: "Start",
        routeId: "r.start",
        risk: RiskLevel.Write,
        requiresConfirm: false,
        group: "Lifecycle",
      },
      {
        id: "stop",
        label: "Stop",
        routeId: "r.stop",
        risk: RiskLevel.Destructive,
        requiresConfirm: false,
        group: "Lifecycle",
      },
    ];
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: { connectionId: "c1", actions: grouped },
    });
    // One "Lifecycle" dropdown trigger + the standalone "Open" button; the
    // grouped actions are not rendered as their own bar buttons.
    expect(bodyButton("Lifecycle")).toBeTruthy();
    expect(bodyButton("Open")).toBeTruthy();
    expect(bodyButton("Start")).toBeUndefined();
    expect(bodyButton("Stop")).toBeUndefined();
    w.unmount();
  });

  it("collapses overflow buttons past the limit into a More menu", () => {
    const many: Action[] = Array.from({ length: 7 }, (_, i) => ({
      id: `a${i}`,
      label: `Act${i}`,
      routeId: `r.a${i}`,
      risk: RiskLevel.Safe,
      requiresConfirm: false,
    }));
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: { connectionId: "c1", actions: many },
    });
    const more = [...document.body.querySelectorAll("button")].find(
      (b) => b.getAttribute("aria-label") === "More actions",
    );
    expect(more).toBeTruthy();
    // 4 inline action buttons + the More trigger = 5 chips; the rest move into
    // the overflow menu (not rendered until opened).
    expect(bodyButton("Act0")).toBeTruthy();
    expect(bodyButton("Act3")).toBeTruthy();
    expect(bodyButton("Act4")).toBeUndefined();
    w.unmount();
  });

  it("is one labelled tab stop that the arrows move through, More included", async () => {
    const many: Action[] = Array.from({ length: 7 }, (_, i) => ({
      id: `a${i}`,
      label: `Act${i}`,
      routeId: `r.a${i}`,
      risk: RiskLevel.Safe,
      requiresConfirm: false,
    }));
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: { connectionId: "c1", actions: many, label: "Table actions" },
    });
    await flushPromises();
    const bar = w.get('[role="toolbar"]');
    expect(bar.attributes("aria-label")).toBe("Table actions");
    const items = bar.findAll("button").map((b) => b.element);
    expect(items.map((b) => b.tabIndex)).toEqual([0, -1, -1, -1, -1]);

    items[0].focus();
    await bar.findAll("button")[0].trigger("keydown", { key: "End" });
    expect(document.activeElement?.getAttribute("aria-label")).toBe(
      "More actions",
    );
    expect(items.map((b) => b.tabIndex)).toEqual([-1, -1, -1, -1, 0]);
    await w.find('[aria-label="More actions"]').trigger("keydown", {
      key: "ArrowRight",
    });
    expect(document.activeElement).toBe(items[0]);

    const more = w.find('[aria-label="More actions"]');
    await more.trigger("keydown", { key: "ArrowDown" });
    await flushPromises();
    expect(document.body.querySelector('[role="menu"]')).toBeTruthy();
    expect(document.activeElement).not.toBe(items[0]);
    w.unmount();
  });

  it("moves what does not fit its room into the More menu when fitting", async () => {
    const three: Action[] = ["One", "Two", "Three"].map((label) => ({
      id: label,
      label,
      routeId: `r.${label}`,
      risk: RiskLevel.Safe,
      requiresConfirm: false,
    }));
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue({
      width: 80,
    } as DOMRect);
    vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(40);
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(180);
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: { connectionId: "c1", actions: three, fit: true },
    });
    await flushPromises();

    expect(bodyButton("One")).toBeTruthy();
    expect(bodyButton("Two")).toBeUndefined();
    expect(
      document.body.querySelector('[aria-label="More actions"]'),
    ).toBeTruthy();
    expect((w.element as HTMLElement).style.flex).toBe("0 1 257px");
    w.unmount();
    vi.restoreAllMocks();
  });

  it("honors a tighter inline action limit", () => {
    const actions: Action[] = [
      {
        id: "inspect",
        label: "Inspect",
        routeId: "r.inspect",
        risk: RiskLevel.Safe,
        requiresConfirm: false,
      },
      {
        id: "rename",
        label: "Rename",
        routeId: "r.rename",
        risk: RiskLevel.Write,
        requiresConfirm: false,
      },
      {
        id: "delete",
        label: "Delete",
        routeId: "r.delete",
        risk: RiskLevel.Destructive,
        requiresConfirm: false,
      },
    ];
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: { connectionId: "c1", actions, maxInline: 2 },
    });

    expect(bodyButton("Inspect")).toBeTruthy();
    expect(bodyButton("Rename")).toBeUndefined();
    expect(bodyButton("Delete")).toBeUndefined();
    expect(
      [...document.body.querySelectorAll("button")].some(
        (b) => b.getAttribute("aria-label") === "More actions",
      ),
    ).toBe(true);
    w.unmount();
  });

  it("uses declarative action params when provided", async () => {
    const action: Action = {
      ...snapshot,
      input: undefined,
      params: { node: "${resource.namespace}", vmid: "${resource.uid}" },
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [action],
        resource: { kind: "vm", namespace: "pve1", name: "web", uid: "101" },
      },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    const url = new URL(posted[0].url, "http://localhost");
    expect(url.searchParams.get("p.node")).toBe("pve1");
    expect(url.searchParams.get("p.vmid")).toBe("101");
    w.unmount();
  });

  it("uses declarative action bodies and preserves raw row identity objects", async () => {
    const action: Action = {
      id: "postgresql.table.row.delete",
      label: "Delete row",
      routeId: "postgresql.table.row.delete",
      method: "DELETE",
      risk: RiskLevel.Destructive,
      requiresConfirm: false,
      params: {
        database: "${resource.scope}",
        schema: "${resource.namespace}",
        table: "${resource.name}",
      },
      body: { key: "${record._key}" },
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [action],
        resource: {
          kind: "table",
          scope: "app",
          namespace: "public",
          name: "users",
          uid: "app.public.users",
        },
        record: { id: 7, name: "alice", _key: { id: 7 } },
      },
    });

    await w.find("button").trigger("click");
    await flushPromises();

    dialogButton("Delete row")!.click();
    await flushPromises();

    const url = new URL(posted[0].url, "http://localhost");
    expect(url.searchParams.get("p.database")).toBe("app");
    expect(url.searchParams.get("p.schema")).toBe("public");
    expect(url.searchParams.get("p.table")).toBe("users");
    expect(posted[0].body).toEqual({ key: { id: 7 } });
    w.unmount();
  });

  it("hides single-row actions for multi-selection and keeps bulk actions", async () => {
    const rename: Action = {
      id: "postgresql.column.rename",
      label: "Rename",
      routeId: "postgresql.column.rename",
      method: "PATCH",
      risk: RiskLevel.Write,
      requiresConfirm: false,
      params: { name: "${record.name}" },
    };
    const deleteRow: Action = {
      id: "postgresql.table.row.delete",
      label: "Delete",
      routeId: "postgresql.table.row.delete",
      method: "DELETE",
      risk: RiskLevel.Destructive,
      requiresConfirm: false,
      params: { table: "${record.table}" },
      body: { key: "${record._key}" },
      bulk: true,
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [rename, deleteRow],
        records: [
          { table: "users", name: "id", _key: { id: 1 } },
          { table: "users", name: "name", _key: { id: 2 } },
        ],
      },
    });

    expect(bodyButton("Rename")).toBeUndefined();
    expect(bodyButton("Delete")).toBeTruthy();

    await w.find("button").trigger("click");
    await flushPromises();

    dialogButton("Delete (2 items)")!.click();
    await flushPromises();

    expect(posted).toHaveLength(2);
    expect(posted.map((p) => p.body)).toEqual([
      { key: { id: 1 } },
      { key: { id: 2 } },
    ]);
    w.unmount();
  });

  it("runs row actions from record context when the row has no resource identity", async () => {
    const action: Action = {
      id: "dns.update",
      label: "Edit",
      routeId: "cloudflare.dns.update",
      method: "PUT",
      risk: RiskLevel.Write,
      requiresConfirm: false,
      params: {
        zone: "${record.zone_id}",
        record: "${record.id}",
      },
      input: {
        groups: [
          {
            name: "DNS",
            fields: [
              {
                key: "ttl",
                label: "TTL",
                type: "number",
                default: "${record.ttl}",
              },
            ],
          },
        ],
      },
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [action],
        record: { id: "rec_1", zone_id: "zone_1", ttl: 300 },
      },
    });

    await w.find("button").trigger("click");
    await flushPromises();
    (document.body.querySelector("form") as HTMLFormElement).dispatchEvent(
      new Event("submit", { cancelable: true, bubbles: true }),
    );
    await flushPromises();

    const url = new URL(posted[0].url, "http://localhost");
    expect(url.searchParams.get("p.zone")).toBe("zone_1");
    expect(url.searchParams.get("p.record")).toBe("rec_1");
    expect((posted[0].body as { ttl: number }).ttl).toBe(300);
    w.unmount();
  });

  it("opens URL actions with input through the generic form and sends selected values as params", async () => {
    const action: Action = {
      id: "open",
      label: "Open",
      routeId: "docker.container.open",
      method: "GET",
      risk: RiskLevel.Safe,
      requiresConfirm: false,
      open: "url",
      params: { id: "${resource.uid}" },
      input: {
        groups: [
          {
            name: "Open",
            fields: [
              {
                key: "port",
                label: "Port",
                type: "select",
                required: true,
                options: [
                  { label: "HTTP 80/tcp", value: "80" },
                  { label: "HTTPS 8443/tcp", value: "https:8443" },
                ],
              },
            ],
          },
        ],
      },
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [action],
        resource: { kind: "container", name: "web", uid: "c-1" },
      },
    });

    await w.find("button").trigger("click");
    await flushPromises();
    expect(posted).toHaveLength(0);
    expect(document.body.textContent).toContain("Port");

    const form = document.body.querySelector("form") as HTMLFormElement;
    const select = w.findComponent({ name: "Select" });
    select.vm.$emit("update:modelValue", "https:8443");
    await flushPromises();
    form.dispatchEvent(
      new Event("submit", { cancelable: true, bubbles: true }),
    );
    await flushPromises();

    expect(posted).toHaveLength(1);
    expect(posted[0].method).toBe("GET");
    expect(posted[0].body).toBeUndefined();
    const url = new URL(posted[0].url, "http://localhost");
    expect(url.searchParams.get("p.id")).toBe("c-1");
    expect(url.searchParams.get("p.port")).toBe("https:8443");
    expect(opened).toEqual(["/proxy/opened/"]);
    w.unmount();
  });

  it("focuses Cancel, not the destructive confirm, so Enter cannot run it", async () => {
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [stop],
        resource: { kind: "container", name: "x", uid: "c-1" },
      },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    expect(dialogButton("Cancel")!.hasAttribute("autofocus")).toBe(true);
    expect(dialogButton("Stop")!.hasAttribute("autofocus")).toBe(false);
    expect(dialogButton("Stop")!.getAttribute("data-p-severity")).toBe(
      "danger",
    );
    w.unmount();
  });

  it("styles privileged actions with the warn tone", () => {
    const exec: Action = {
      id: "exec",
      label: "Exec",
      routeId: "x.exec",
      risk: RiskLevel.Privileged,
      requiresConfirm: false,
    };
    const w = mount(ActionBar, {
      props: { connectionId: "c1", actions: [exec] },
    });
    expect(w.get("button").attributes("data-p-severity")).toBe("warn");
  });

  it("requires typing the target name for a critical action", async () => {
    const drop: Action = {
      id: "drop",
      label: "Drop database",
      routeId: "pg.database.drop",
      method: "DELETE",
      risk: RiskLevel.Destructive,
      critical: true,
      requiresConfirm: true,
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [drop],
        resource: { kind: "database", name: "sales", uid: "sales" },
      },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    expect(posted.map((p) => p.confirm)).toEqual([null]);
    const confirm = dialogButton("Drop database")!;
    expect(confirm.disabled).toBe(true);
    const typed = document.body.querySelector(
      '[role="dialog"] input',
    ) as HTMLInputElement;
    typed.value = "sale";
    typed.dispatchEvent(new Event("input"));
    await flushPromises();
    expect(dialogButton("Drop database")!.disabled).toBe(true);
    typed.value = "sales";
    typed.dispatchEvent(new Event("input"));
    await flushPromises();
    dialogButton("Drop database")!.click();
    await flushPromises();
    expect(posted.map((p) => p.confirm)).toEqual([null, "sales"]);
    w.unmount();
  });

  it("focuses the typed name, not the input form, for a critical action", async () => {
    const restore: Action = {
      id: "restore",
      label: "Restore database",
      routeId: "pg.database.restore",
      method: "POST",
      risk: RiskLevel.Destructive,
      critical: true,
      requiresConfirm: true,
      input: {
        groups: [
          {
            name: "Restore",
            fields: [{ key: "snapshot", label: "Snapshot", type: "text" }],
          },
        ],
      },
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [restore],
        resource: { kind: "database", name: "sales", uid: "sales" },
      },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    expect(document.body.textContent).not.toContain("to confirm");
    dialogButton("Restore database")!.click();
    await flushPromises();
    await vi.waitFor(() => {
      const label = [
        ...document.body.querySelectorAll("[role=dialog] label"),
      ].find((l) => l.textContent?.includes("to confirm")) as HTMLLabelElement;
      expect(document.activeElement?.id).toBe(label.htmlFor);
    });
    // The Dialog refocuses its [autofocus] element once the enter transition
    // ends, so the chosen target must carry it.
    expect(document.activeElement?.hasAttribute("autofocus")).toBe(true);
    w.unmount();
  });

  it("cancels a typed confirmation without asking to discard it", async () => {
    const drop: Action = {
      id: "drop",
      label: "Drop database",
      routeId: "pg.database.drop",
      method: "DELETE",
      risk: RiskLevel.Destructive,
      critical: true,
      requiresConfirm: true,
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [drop],
        resource: { kind: "database", name: "sales", uid: "sales" },
      },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    const typed = document.body.querySelector(
      '[role="dialog"] input',
    ) as HTMLInputElement;
    typed.value = "sal";
    typed.dispatchEvent(new Event("input"));
    await flushPromises();
    const asked: ConfirmationOptions[] = [];
    const onConfirm = (o: ConfirmationOptions) => void asked.push(o);
    ConfirmationEventBus.on("confirm", onConfirm);
    dialogButton("Cancel")!.click();
    await flushPromises();
    ConfirmationEventBus.off("confirm", onConfirm);
    expect(asked).toHaveLength(0);
    expect(
      w.findComponent({ name: "ActionConfirmDialog" }).props("action"),
    ).toBeNull();
    expect(posted.map((p) => p.confirm)).toEqual([null]);
    w.unmount();
  });

  it("cancels a held action with filled input without asking to discard it", async () => {
    const restore: Action = {
      id: "restore",
      label: "Restore database",
      routeId: "pg.database.restore",
      method: "POST",
      risk: RiskLevel.Destructive,
      critical: true,
      requiresConfirm: true,
      input: {
        groups: [
          {
            name: "Restore",
            fields: [{ key: "snapshot", label: "Snapshot", type: "text" }],
          },
        ],
      },
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [restore],
        resource: { kind: "database", name: "sales", uid: "sales" },
      },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    const field = document.body.querySelector(
      '[role="dialog"] input',
    ) as HTMLInputElement;
    field.value = "nightly";
    field.dispatchEvent(new Event("input"));
    await flushPromises();
    dialogButton("Restore database")!.click();
    await flushPromises();
    expect(posted.map((p) => p.confirm)).toEqual([null]);
    const asked: ConfirmationOptions[] = [];
    const onConfirm = (o: ConfirmationOptions) => void asked.push(o);
    ConfirmationEventBus.on("confirm", onConfirm);
    dialogButton("Cancel")!.click();
    await flushPromises();
    ConfirmationEventBus.off("confirm", onConfirm);
    expect(asked).toHaveLength(0);
    expect(
      w.findComponent({ name: "ActionConfirmDialog" }).props("action"),
    ).toBeNull();
    w.unmount();
  });

  it("reports partial bulk failure and still refreshes", async () => {
    installFetch((url, init) => {
      const body = init?.body ? JSON.parse(init.body as string) : {};
      posted.push({ url, body });
      return body.key?.id === 2
        ? { status: 500, body: { error: "locked" } }
        : { body: { ok: true } };
    });
    const del: Action = {
      id: "del",
      label: "Delete",
      routeId: "t.row.delete",
      method: "DELETE",
      risk: RiskLevel.Write,
      requiresConfirm: false,
      body: { key: "${record._key}" },
      bulk: true,
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [del],
        records: [
          { name: "a", _key: { id: 1 } },
          { name: "b", _key: { id: 2 } },
          { name: "c", _key: { id: 3 } },
        ],
      },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    expect(posted).toHaveLength(3);
    expect(w.emitted("done")).toHaveLength(1);
    w.unmount();
  });

  it("treats the same object selected twice as one target", async () => {
    const rename: Action = {
      id: "rename",
      label: "Rename",
      routeId: "t.rename",
      risk: RiskLevel.Write,
      requiresConfirm: false,
    };
    const row = { name: "row-1", _key: { id: 1 } };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [rename],
        records: [row, { ...row }],
      },
    });
    expect(bodyButton("Rename")).toBeTruthy();
    w.unmount();
  });

  it("runs every bulk target, reports n of m and lists each failure", async () => {
    const calls: number[] = [];
    installFetch((_url, init) => {
      const body = init?.body ? JSON.parse(init.body as string) : {};
      calls.push(body.key?.id);
      return body.key?.id === 1 || body.key?.id === 4
        ? { status: 409, body: { error: `Row ${body.key.id} is locked.` } }
        : { body: { ok: true } };
    });
    const toasts: Record<string, unknown>[] = [];
    const onAdd = (m: unknown) => toasts.push(m as Record<string, unknown>);
    ToastEventBus.on("add", onAdd);
    const del: Action = {
      id: "del",
      label: "Delete",
      routeId: "t.row.delete",
      method: "DELETE",
      risk: RiskLevel.Write,
      requiresConfirm: false,
      target: "${record.name}",
      body: { key: "${record._key}" },
      bulk: true,
      noun: { one: "row", other: "rows" },
    };
    const records = [1, 2, 3, 4, 5].map((id) => ({
      name: `row-${id}`,
      _key: { id },
    }));
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [del],
        records: [...records, records[2]],
      },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    ToastEventBus.off("add", onAdd);

    expect(calls.sort()).toEqual([1, 2, 3, 4, 5]);
    expect(w.emitted("done")).toHaveLength(1);
    const toast = toasts.at(-1)!;
    expect(toast.summary).toBe("Delete 5 rows: 3 of 5 succeeded");
    expect(toast.detail).toBe(
      "row-1: Row 1 is locked.\nrow-4: Row 4 is locked.",
    );

    w.unmount();
    const results = mount(BulkResultDialog, { attachTo: document.body });
    (toast.action as { run: () => void }).run();
    await flushPromises();
    const dialog = document.body.querySelector('[role="dialog"]')!;
    expect(dialog.textContent).toContain("Delete 5 rows: 3 of 5 succeeded");
    expect(dialog.textContent).toContain(
      "Successful rows were not rolled back.",
    );
    expect(dialog.querySelectorAll("tbody svg, tbody [data-icon]").length).toBe(
      5,
    );
    expect(
      [...dialog.querySelectorAll("thead th")].map((th) =>
        th.textContent?.trim(),
      )[0],
    ).toBe("Row");
    const rows = [...dialog.querySelectorAll("tbody tr")].map((r) =>
      [...r.querySelectorAll("td")].map((c) => c.textContent?.trim()).join(" "),
    );
    expect(rows).toEqual([
      "row-1 Conflict Row 1 is locked.",
      "row-4 Conflict Row 4 is locked.",
      "row-2 Succeeded",
      "row-3 Succeeded",
      "row-5 Succeeded",
    ]);
    dialogButton("Done")!.click();
    await flushPromises();
    expect(bulkResult.value).toBeNull();

    // The toast may have expired: the toolbar entry reopens the same result
    // until the next action starts.
    const reopen = mount(LastBulkResultButton, {
      attachTo: document.body,
      props: { connectionId: "c1" },
    });
    await reopen.find("button").trigger("click");
    await flushPromises();
    expect(bulkResult.value?.title).toBe("Delete 5 rows");
    expect(
      mount(LastBulkResultButton, { props: { connectionId: "other" } }).html(),
    ).not.toContain("button");
    bulkResult.value = null;
    const next = mount(ActionBar, {
      props: { connectionId: "c1", actions: [del], records: [records[1]] },
    });
    await next.find("button").trigger("click");
    await flushPromises();
    expect(lastBulkResult.value).toBeNull();
    next.unmount();
    reopen.unmount();
    results.unmount();
  });

  it("keeps one dock tab per record identity while the record updates", async () => {
    const logs: Action = {
      id: "logs",
      label: "Logs",
      routeId: "x.logs",
      risk: RiskLevel.Safe,
      requiresConfirm: false,
      open: "dock",
      panel: "log_stream",
    };
    const w = mount(ActionBar, {
      props: {
        connectionId: "c1",
        actions: [logs],
        record: { id: "p1", cpu: 1 },
      },
    });
    await w.find("button").trigger("click");
    await w.setProps({ record: { id: "p1", cpu: 2 } });
    await w.find("button").trigger("click");
    const dockStore = useDockStore();
    expect(dockStore.state("c1").items.map((i) => i.id)).toEqual(["logs:p1"]);
  });

  it("exchanges a connection proxy URL for a one-time proxy-origin link", async () => {
    const link = "http://127.0.0.1:8082/__shellcn/proxy-auth?code=x";
    installFetch((url, init) => {
      posted.push({
        url,
        method: init?.method,
        body: init?.body ? JSON.parse(init.body as string) : undefined,
      });
      return url.endsWith("/proxy-session")
        ? { body: { url: link } }
        : {
            body: {
              url: "/api/connections/c%2F1/proxy/services/default/web/80/?a=1",
            },
          };
    });
    const action: Action = {
      id: "open",
      label: "Open",
      routeId: "k8s.service.open",
      method: "GET",
      risk: RiskLevel.Safe,
      requiresConfirm: false,
      open: "url",
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: { connectionId: "c/1", actions: [action] },
    });

    await w.find("button").trigger("click");
    await flushPromises();

    const mint = posted.find((p) => p.url.endsWith("/proxy-session"));
    expect(mint?.method).toBe("POST");
    expect(mint?.url).toContain("/connections/c%2F1/proxy-session");
    expect(mint?.body).toEqual({ path: "/services/default/web/80/?a=1" });
    expect(opened).toEqual([link]);
    w.unmount();
  });
});

describe("ActionBar hierarchy", () => {
  const write = (id: string, extra: Partial<Action> = {}): Action => ({
    id,
    label: id,
    routeId: `x.${id}`,
    risk: RiskLevel.Write,
    requiresConfirm: false,
    ...extra,
  });
  const prune: Action = {
    id: "Prune",
    label: "Prune",
    routeId: "x.prune",
    risk: RiskLevel.Destructive,
    requiresConfirm: true,
  };

  function buttons(w: ReturnType<typeof mount>) {
    return w.findAll("button").map((b) => ({
      label: b.attributes("aria-label"),
      solid: !b.classes().some((c) => c.startsWith("border")),
      severity: b.attributes("data-p-severity"),
    }));
  }

  it("gives a toolbar one solid primary and trails destructive actions", () => {
    const w = mount(ActionBar, {
      props: {
        connectionId: "c1",
        primary: true,
        actions: [prune, write("Pull"), write("Build")],
      },
    });
    expect(buttons(w)).toEqual([
      { label: "Pull", solid: true, severity: undefined },
      { label: "Build", solid: false, severity: "secondary" },
      { label: "Prune", solid: false, severity: "danger" },
    ]);
  });

  it("folds labelled actions with icons to icon buttons that keep their name", () => {
    const icon = { type: "lucide", value: "terminal" } as Action["icon"];
    const w = mount(ActionBar, {
      props: {
        connectionId: "c1",
        folded: true,
        actions: [write("Shell", { icon }), write("Plain")],
      },
    });
    const [shell, plain] = w.findAll("button");
    expect(shell.attributes("aria-label")).toBe("Shell");
    expect(shell.text()).toBe("");
    expect(plain.text()).toBe("Plain");
  });

  it("keeps a detail header free of solid buttons", () => {
    const debug: Action = {
      id: "Debug",
      label: "Debug",
      routeId: "x.debug",
      risk: RiskLevel.Privileged,
      requiresConfirm: true,
    };
    const w = mount(ActionBar, {
      props: {
        connectionId: "c1",
        actions: [debug, write("Rename"), prune],
        resource: { kind: "pod", name: "web", uid: "u" },
      },
    });
    expect(buttons(w).every((b) => !b.solid)).toBe(true);
    expect(buttons(w).map((b) => b.severity)).toEqual([
      "warn",
      "secondary",
      "danger",
    ]);
  });

  it("styles a menu of only destructive actions as danger", () => {
    const w = mount(ActionBar, {
      props: {
        connectionId: "c1",
        actions: [
          write("Rename"),
          { ...prune, id: "t", label: "Truncate", group: "Danger zone" },
          { ...prune, id: "d", label: "Drop", group: "Danger zone" },
        ],
      },
    });
    const menu = w
      .findAll("button")
      .find((b) => b.attributes("aria-label") === "Danger zone")!;
    expect(menu.attributes("data-p-severity")).toBe("danger");
  });

  it("shows a visible tooltip and an accessible name on icon-only actions", async () => {
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [
          write("Apply YAML", {
            iconOnly: true,
            icon: { type: "lucide", value: "file-up" },
          }),
        ],
      },
    });
    const button = w.get("button");
    expect(button.attributes("aria-label")).toBe("Apply YAML");
    expect(button.text()).toBe("");
    await button.trigger("mouseenter");
    await new Promise((r) => setTimeout(r, 0));
    expect(document.body.querySelector('[role="tooltip"]')?.textContent).toBe(
      "Apply YAML",
    );
    w.unmount();
  });
});

describe("ActionBar privileged confirmation", () => {
  const terminate: Action = {
    id: "terminate",
    label: "Terminate session",
    routeId: "pg.session.terminate",
    method: "POST",
    risk: RiskLevel.Privileged,
    requiresConfirm: true,
    target: "${record.pid} (${record.usename})",
    confirmPhrase: "${record.pid}",
    confirmText: "End backend ${record.pid}?",
  };

  it("names the target, styles the confirm as danger and requires the typed pid", async () => {
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [terminate],
        record: { pid: 1234, usename: "alice" },
      },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    const dialog = document.body.querySelector('[role="dialog"]')!;
    expect(dialog.textContent).toContain("Terminate session 1234 (alice)");
    expect(dialog.textContent).toContain("End backend 1234?");
    const confirm = dialogButton("Terminate session")!;
    expect(confirm.getAttribute("data-p-severity")).toBe("danger");
    expect(confirm.disabled).toBe(true);
    const typed = dialog.querySelector("input") as HTMLInputElement;
    typed.value = "1234";
    typed.dispatchEvent(new Event("input"));
    await flushPromises();
    dialogButton("Terminate session")!.click();
    await flushPromises();
    expect(posted).toHaveLength(1);
    expect(posted[0].url).toContain("pg.session.terminate");
    w.unmount();
  });

  it("lists the selected targets of a bulk privileged action", async () => {
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [
          {
            ...terminate,
            bulk: true,
            noun: { one: "session", other: "sessions" },
            confirmText: "Clients are disconnected.",
          },
        ],
        records: [
          { pid: 1, usename: "a" },
          { pid: 2, usename: "b" },
        ],
      },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    const dialog = document.body.querySelector('[role="dialog"]')!;
    const list = dialog.querySelector('[aria-label="Selected items"]')!;
    expect(list.textContent).toContain("1 (a)");
    expect(list.textContent).toContain("2 (b)");
    expect(dialog.textContent).toContain(
      "Terminate 2 sessions? Clients are disconnected.",
    );
    expect(dialog.textContent).toContain(
      "Enter the number of selected sessions.",
    );
    expect(dialogButton("Terminate 2 sessions")).toBeTruthy();
    w.unmount();
  });

  it("confirms a previewed action with a summary, the listed items and a counted button, posting only the listed ids", async () => {
    installFetch((url, init) => {
      if (url.includes("res.prunable"))
        return {
          body: {
            items: [
              { id: "v1", name: "cache", detail: "local", size: 1024 },
              { id: "v2", name: "scratch", detail: "local", size: 2048 },
            ],
            total: 2,
          },
        };
      posted.push({
        url,
        method: init?.method,
        body: init?.body ? JSON.parse(init.body as string) : undefined,
      });
      return {
        body: {
          ok: true,
          done: ["cache"],
          skipped: [{ id: "v2", name: "scratch", reason: "now in use" }],
        },
      };
    });
    const toasts: Record<string, unknown>[] = [];
    const onAdd = (m: unknown) => toasts.push(m as Record<string, unknown>);
    ToastEventBus.on("add", onAdd);
    const prune: Action = {
      id: "prune",
      label: "Prune unused",
      routeId: "res.prune",
      method: "POST",
      risk: RiskLevel.Destructive,
      requiresConfirm: true,
      confirmText: "Their data is permanently deleted.",
      noun: { one: "volume", other: "volumes" },
      verb: "Delete",
      preview: {
        source: { routeId: "res.prunable" },
        detailField: "detail",
        sizeField: "size",
        done: "deleted",
      },
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: { connectionId: "c1", actions: [prune] },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    const dialog = document.body.querySelector('[role="dialog"]')!;
    expect(dialog.textContent).toContain("2 volumes, 3.0 KiB will be freed");
    expect(dialog.textContent).toContain("scratch");
    const list = dialog.querySelector('[data-test="preview-list"]')!;
    expect(list.getAttribute("tabindex")).toBe("0");
    expect(list.getAttribute("role")).toBe("region");
    expect(dialogButton("Cancel")).toBeTruthy();
    dialogButton("Delete 2 volumes")!.click();
    await flushPromises();
    ToastEventBus.off("add", onAdd);
    expect(posted.map((p) => new URL(p.url, "http://x").pathname)).toEqual([
      "/api/connections/c1/x/res.prune",
    ]);
    expect(posted[0].body).toEqual({ ids: ["v1", "v2"] });
    expect(toasts.at(-1)).toMatchObject({
      severity: "warn",
      summary: "Prune unused: 1 deleted, 1 skipped: now in use",
    });
    w.unmount();
  });

  it("reports an action that partly succeeded as a warning with the skipped items, not as a success", async () => {
    installFetch(() => ({
      body: {
        ok: false,
        done: ["cn=a,dc=x"],
        skipped: [
          {
            id: "cn=b,dc=x",
            name: "cn=b,dc=x",
            reason: "line 4: No such object.",
          },
          {
            id: "cn=c,dc=x",
            name: "cn=c,dc=x",
            reason: "not applied: an earlier record failed",
          },
        ],
      },
    }));
    const toasts: Record<string, unknown>[] = [];
    const onAdd = (m: unknown) => toasts.push(m as Record<string, unknown>);
    ToastEventBus.on("add", onAdd);
    const importAction: Action = {
      id: "import",
      label: "Import LDIF",
      routeId: "res.import",
      method: "POST",
      risk: RiskLevel.Write,
      requiresConfirm: false,
      noun: { one: "record", other: "records" },
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: { connectionId: "c1", actions: [importAction] },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    ToastEventBus.off("add", onAdd);
    expect(toasts.at(-1)).toMatchObject({
      severity: "warn",
      summary: "Import LDIF: 1 done, 2 skipped",
    });
    expect(String(toasts.at(-1)!.detail)).toContain(
      "cn=b,dc=x: line 4: No such object.",
    );
    expect(toasts.some((t) => String(t.summary).includes("succeeded"))).toBe(
      false,
    );
    w.unmount();
  });

  it("says when more match than one confirm lists, and counts the listed ones", async () => {
    const page = (from: number, n: number) =>
      Array.from({ length: n }, (_, i) => ({
        id: `c${from + i}`,
        name: `c${from + i}`,
      }));
    installFetch((url) => {
      const u = new URL(url, "http://x");
      const cursor = u.searchParams.get("cursor");
      return cursor
        ? { body: { items: page(500, 500), nextCursor: "", total: 1200 } }
        : { body: { items: page(0, 500), nextCursor: "500", total: 1200 } };
    });
    const prune: Action = {
      id: "prune",
      label: "Prune stopped",
      routeId: "res.prune",
      method: "POST",
      risk: RiskLevel.Destructive,
      requiresConfirm: true,
      critical: true,
      noun: { one: "container", other: "containers" },
      verb: "Remove",
      preview: { source: { routeId: "res.prunable" }, done: "removed" },
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: { connectionId: "c1", actions: [prune] },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    const dialog = document.body.querySelector('[role="dialog"]')!;
    expect(dialog.textContent).toContain("1200 containers match");
    expect(dialog.textContent).toContain(
      "Only the first 1000 are listed and removed",
    );
    expect(dialog.textContent).not.toContain("to confirm");
    expect(dialogButton("Remove 1000 containers")).toBeTruthy();
    w.unmount();
  });

  it("lists and counts each id once when a source repeats rows across pages", async () => {
    const page = (from: number, n: number) =>
      Array.from({ length: n }, (_, i) => ({
        id: `c${from + i}`,
        name: `c${from + i}`,
      }));
    installFetch((url) => {
      const cursor = new URL(url, "http://x").searchParams.get("cursor");
      return cursor
        ? { body: { items: page(400, 500), nextCursor: "" } }
        : { body: { items: page(0, 500), nextCursor: "500" } };
    });
    const prune: Action = {
      id: "prune",
      label: "Prune stopped",
      routeId: "res.prune",
      method: "POST",
      risk: RiskLevel.Destructive,
      requiresConfirm: true,
      critical: true,
      noun: { one: "container", other: "containers" },
      verb: "Remove",
      preview: { source: { routeId: "res.prunable" } },
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: { connectionId: "c1", actions: [prune] },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    const dialog = document.body.querySelector('[role="dialog"]')!;
    expect(dialog.textContent).toContain("900 containers");
    expect(dialog.textContent).not.toContain("to confirm");
    expect(
      dialog.querySelectorAll('[data-test="preview-list"] li'),
    ).toHaveLength(900);
    expect(dialogButton("Remove 900 containers")).toBeTruthy();
    w.unmount();
  });

  it("keeps a previewed action disabled when nothing would be affected", async () => {
    installFetch(() => ({ body: { items: [] } }));
    const prune: Action = {
      id: "prune",
      label: "Prune networks",
      routeId: "res.prune",
      method: "POST",
      risk: RiskLevel.Destructive,
      requiresConfirm: true,
      noun: { one: "network", other: "networks" },
      preview: {
        source: { routeId: "res.prunable" },
        emptyText: "No unused networks.",
      },
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: { connectionId: "c1", actions: [prune] },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    expect(document.body.textContent).toContain("No unused networks.");
    expect(dialogButton("Prune networks")!.disabled).toBe(true);
    w.unmount();
  });
});
