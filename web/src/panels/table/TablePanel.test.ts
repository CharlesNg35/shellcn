/* eslint-disable vue/one-component-per-file */
import { ROW_KEY, ROW_REF, rowRef, type Row } from "@/types/projection";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { defineComponent, h, KeepAlive } from "vue";
import { mount, flushPromises } from "@vue/test-utils";
import { setActivePinia, createPinia } from "pinia";
import ConfirmDialog from "primevue/confirmdialog";
import { installFetch } from "@/test/fetchMock";
import { setApiErrorHandler } from "@/api/client";
import { seedConnection } from "@/test/seedConnection";
import { useConnectionsStore } from "@/stores/connections";
import TablePanel from "./TablePanel.vue";
import { usePreferencesState } from "@/stores/preferences";
import {
  ColumnType,
  RiskLevel,
  type Action,
  type Column,
} from "@/types/projection";
import CodeTextEditor from "../shared/CodeTextEditor.vue";
import { useDockStore } from "@/stores/dock";

const columns: Column[] = [
  { key: "name", label: "Name", sortable: true },
  { key: "state", label: "State" },
];

const editableColumns: Column[] = [
  { key: "name", label: "Name", sortable: true, readOnly: true },
  { key: "state", label: "State", editable: true, editor: "text" },
];

function row(id: string, name: string, state = "running") {
  return { [ROW_REF]: { kind: "container", name, uid: id }, name, state };
}

beforeEach(() => {
  setActivePinia(createPinia());
  seedConnection();
  installFetch((url) => {
    const u = new URL(url, "http://h");
    const cursor = u.searchParams.get("cursor");
    const filter = u.searchParams.get("filter");
    if (filter === "beta")
      return { body: { items: [row("b", "beta")], nextCursor: "", total: 1 } };
    if (cursor === "c2")
      return { body: { items: [row("c", "gamma")], nextCursor: "", total: 3 } };
    return {
      body: {
        items: [row("a", "alpha"), row("b", "beta")],
        nextCursor: "c2",
        total: 3,
      },
    };
  });
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

function bodyButton(text: string): HTMLButtonElement | undefined {
  return [...document.body.querySelectorAll("button")].find(
    (b) => b.textContent?.trim() === text,
  ) as HTMLButtonElement | undefined;
}

class FakeSocket {
  readyState = 1;
  closed = false;
  listeners = new Map<string, Array<(ev: unknown) => void>>();

  addEventListener(type: string, listener: (ev: unknown) => void): void {
    this.listeners.set(type, [...(this.listeners.get(type) ?? []), listener]);
  }

  send(): void {}

  close(): void {
    this.closed = true;
  }

  emit(type: string, ev: unknown): void {
    for (const listener of this.listeners.get(type) ?? []) listener(ev);
  }
}

describe("TablePanel", () => {
  it("renders manifest columns and rows, paginates server-side", async () => {
    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "docker.container.list" },
        config: { columns },
      },
    });
    await flushPromises();
    expect(w.findAll("thead th").map((t) => t.text())).toEqual([
      "Name",
      "State",
      "Row menu",
    ]);
    expect(w.findAll("tbody tr")).toHaveLength(2);

    w.findComponent({ name: "Paginator" }).vm.$emit("page", {
      first: 2,
      rows: 50,
    });
    await flushPromises();
    expect(w.findAll("tbody tr")).toHaveLength(1);
    expect(w.text()).toContain("gamma");
  });

  it("shows the table's note above the rows", async () => {
    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "docker.container.list" },
        config: { columns, note: "Values stay hidden until revealed." },
      },
    });
    await flushPromises();
    expect(w.get('[data-test="table-note"]').text()).toBe(
      "Values stay hidden until revealed.",
    );
  });

  it("re-lists once the connection's dialog closes", async () => {
    let calls = 0;
    vi.unstubAllGlobals();
    installFetch(() => {
      calls++;
      return { body: { items: [row("a", "alpha")], nextCursor: "", total: 1 } };
    });
    mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "docker.container.list" },
        config: { columns },
      },
    });
    await flushPromises();
    const before = calls;
    const dock = useDockStore();
    dock.openDialog("c1", {
      id: "d",
      title: "Edit",
      panel: "code_editor",
      source: { routeId: "x.value" },
    });
    await flushPromises();
    expect(calls).toBe(before);
    dock.closeDialog("c1");
    await flushPromises();
    expect(calls).toBe(before + 1);
  });

  it("shows a failed listing in place with Retry, which the app does not toast again", async () => {
    vi.unstubAllGlobals();
    installFetch(() => ({ status: 500, body: { error: "upstream down" } }));
    const seen: number[] = [];
    setApiErrorHandler((err) => seen.push(err.status));
    try {
      const w = mount(TablePanel, {
        props: {
          connectionId: "c1",
          source: { routeId: "docker.container.list" },
          config: { columns },
        },
      });
      await flushPromises();
      expect(w.text()).toContain("upstream down");
      expect(w.text()).toContain("Retry");
      expect(seen).toEqual([]);
    } finally {
      setApiErrorHandler(null);
    }
  });

  it("shows no note line when none is declared", async () => {
    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "docker.container.list" },
        config: { columns },
      },
    });
    await flushPromises();
    expect(w.find('[data-test="table-note"]').exists()).toBe(false);
  });

  it("uses the previous page nextCursor instead of treating cursor as an offset", async () => {
    const cursors: Array<string | null> = [];
    vi.unstubAllGlobals();
    installFetch((url) => {
      const u = new URL(url, "http://h");
      cursors.push(u.searchParams.get("cursor"));
      return u.searchParams.get("cursor") === "opaque-next"
        ? { body: { items: [row("b", "beta")], nextCursor: "", total: 2 } }
        : {
            body: {
              items: [row("a", "alpha")],
              nextCursor: "opaque-next",
              total: 2,
            },
          };
    });
    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "docker.container.list" },
        config: { columns },
      },
    });
    await flushPromises();

    w.findComponent({ name: "Paginator" }).vm.$emit("page", {
      first: 1,
      rows: 50,
    });
    await flushPromises();

    expect(cursors).toEqual([null, "opaque-next"]);
    expect(w.text()).toContain("beta");
  });

  it("bounds and titles long cell values", async () => {
    const longValue = "sha256:" + "a".repeat(96);
    vi.unstubAllGlobals();
    installFetch(() => ({
      body: {
        items: [row("long", longValue)],
        nextCursor: "",
        total: 1,
      },
    }));

    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "docker.container.list" },
        config: {
          columns: [{ key: "name", label: "Image", width: "12rem" }],
        },
      },
    });
    await flushPromises();

    const cell = w.get('[data-test="table-cell-value"]');
    const text = cell.get("[data-cell-text]");
    expect(text.classes()).toContain("truncate");
    expect(cell.attributes("title")).toBeUndefined();
    Object.defineProperty(text.element, "scrollWidth", { value: 400 });
    Object.defineProperty(text.element, "clientWidth", { value: 160 });
    await text.trigger("mouseover");
    expect(cell.attributes("title")).toBe(longValue);
    expect(w.get('[data-test="data-grid"]').attributes("style")).toContain(
      "--cw-0: 192px",
    );
    expect(w.get("thead th").attributes("style")).toContain(
      "width: var(--cw-0)",
    );
  });

  it("shows old and zero dates as stored, never as an empty dash", async () => {
    vi.unstubAllGlobals();
    const values = [
      "1965-04-02",
      "1970-01-01T00:00:00Z",
      "0001-01-01",
      "0001-01-01T00:00:00Z",
    ];
    installFetch(() => ({
      body: {
        items: values.map((finished, i) => ({
          ...row(`r${i}`, `n${i}`),
          finished,
        })),
        nextCursor: "",
        total: values.length,
      },
    }));
    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "docker.container.list" },
        config: {
          columns: [
            { key: "finished", label: "Finished", type: ColumnType.DateTime },
          ],
        },
      },
    });
    await flushPromises();
    const cells = w
      .findAll('[data-test="table-cell-value"]')
      .map((c) => c.text());
    expect(cells).toHaveLength(4);
    expect(cells).not.toContain("—");
    expect(cells[0]).toBe("1965-04-02");
    expect(cells[2]).toBe("0001-01-01");
    expect(cells[1]).toMatch(/1970/);
    expect(cells[3]).not.toBe("—");
    expect(cells[3]).not.toBe("");
  });

  it("renders icon columns with compact cells", async () => {
    vi.unstubAllGlobals();
    installFetch(() => ({
      body: {
        items: [{ name: "web", kindIcon: "monitor" }],
        nextCursor: "",
        total: 1,
      },
    }));

    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "proxmox.guest.list" },
        config: {
          columns: [
            { key: "kindIcon", label: "", type: "icon" },
            { key: "name", label: "Name" },
          ],
        },
      },
    });
    await flushPromises();

    expect(w.get('[data-test="data-grid"]').attributes("style")).toContain(
      "--cw-0: 44px",
    );
    expect(w.find('[data-test="table-cell-value"] svg').exists()).toBe(true);
  });

  it("colours a badge by its key and reads its text from textKey", async () => {
    vi.unstubAllGlobals();
    installFetch(() => ({
      body: {
        items: [
          { name: "web", state: "exited", status: "Exited (0) 2 hours ago" },
        ],
        nextCursor: "",
        total: 1,
      },
    }));
    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "x.list" },
        config: {
          columns: [
            { key: "name", label: "Name" },
            {
              key: "state",
              label: "Status",
              type: "badge",
              textKey: "status",
              severities: { exited: "secondary" },
            },
          ],
        },
      },
    });
    await flushPromises();
    const tag = w.get('td[data-col="state"] [data-pc-name="tag"]');
    expect(tag.text()).toBe("Exited (0) 2 hours ago");
  });

  it("shows an edit affordance only for explicitly editable cells", async () => {
    vi.unstubAllGlobals();
    installFetch(() => ({
      body: {
        items: [row("a", "alpha")],
        nextCursor: "",
        total: 1,
      },
    }));

    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "db.table.rows" },
        config: {
          columns: editableColumns,
          editable: true,
          rowKey: ["name"],
          update: { routeId: "db.row.update", method: "POST" },
        },
      },
    });
    await flushPromises();

    const cells = w.findAll('[data-test="table-cell-value"]');
    expect(cells[0].classes()).not.toContain("hover:bg-primary-50");
    expect(cells[1].classes()).toContain("hover:bg-primary-50");
  });

  it("summarizes structured values and opens JSON editing explicitly", async () => {
    vi.unstubAllGlobals();
    installFetch((_url, init) => {
      if (init?.method === "POST") {
        return { body: { ok: true } };
      }
      return {
        body: {
          items: [
            {
              [ROW_KEY]: { id: 1 },
              id: 1,
              metadata: { labels: { app: "web" }, replicas: 2 },
            },
          ],
          nextCursor: "",
          total: 1,
        },
      };
    });

    const w = mount(TablePanel, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        source: { routeId: "db.table.rows" },
        config: {
          columns: [
            { key: "id", label: "ID", type: "number", readOnly: true },
            {
              key: "metadata",
              label: "Metadata",
              type: "json",
              editable: true,
              editor: "json",
            },
          ],
          editable: true,
          update: { routeId: "db.row.update", method: "POST" },
        },
      },
    });
    await flushPromises();

    expect(w.text()).toContain("{labels: {…}, replicas: 2}");
    expect(w.text()).not.toContain("[object Object]");
    const edit = [...document.body.querySelectorAll("button")].find(
      (b) => b.getAttribute("aria-label") === "Edit JSON",
    ) as HTMLButtonElement;
    expect(edit).toBeTruthy();
    edit.click();
    await flushPromises();
    expect(w.findComponent(CodeTextEditor).props("value")).toContain(
      '"replicas": 2',
    );
    w.unmount();
  });

  it("shows and saves JSON documents digit for digit, JSON null apart from NULL", async () => {
    const doc = '{"big": 9223372036854775809, "huge": 1e400, "n": null}';
    const posts: unknown[] = [];
    installFetch((_url, init) => {
      if (init?.method === "POST") {
        posts.push(JSON.parse(String(init.body)));
        return { body: { ok: true } };
      }
      return {
        body: {
          items: [
            {
              [ROW_KEY]: { id: 1 },
              id: 1,
              doc: { $json: doc },
              labels: { $json: "x" },
            },
            { [ROW_KEY]: { id: 2 }, id: 2, doc: { $json: "null" } },
            { [ROW_KEY]: { id: 3 }, id: 3, doc: null },
          ],
          nextCursor: "",
          total: 3,
        },
      };
    });
    const w = mount(TablePanel, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        source: { routeId: "db.table.rows" },
        config: {
          columns: [
            { key: "id", label: "ID", type: "number", readOnly: true },
            {
              key: "doc",
              label: "Doc",
              type: "json",
              dataType: "jsonb",
              nullable: true,
              editable: true,
              editor: "json",
            },
            { key: "labels", label: "Labels", type: "json", readOnly: true },
          ],
          editable: true,
          update: { routeId: "db.row.update", method: "POST" },
        },
      },
    });
    await flushPromises();
    const cell = (id: number) =>
      w.get(`tbody tr:nth-child(${id}) td[data-col="doc"]`);
    expect(cell(1).text()).toContain(
      "{big: 9223372036854775809, huge: 1e400, n: null}",
    );
    expect(cell(2).text()).toBe("null");
    expect(cell(2).find(".italic").exists()).toBe(false);
    expect(cell(2).find(".font-mono").exists()).toBe(true);
    expect(cell(3).find(".italic").text()).toBe("NULL");
    // A column whose source type is not json/jsonb keeps the marker's shape
    // as its data.
    expect(
      w.get('tbody tr:nth-child(1) td[data-col="labels"]').text(),
    ).toContain("$json");

    const openEdit = async () => {
      (
        cell(1).element.querySelector(
          '[aria-label="Edit JSON"]',
        ) as HTMLButtonElement
      ).click();
      await flushPromises();
    };
    const save = async () => {
      (
        [...document.body.querySelectorAll("button")].find(
          (b) => b.textContent?.trim() === "Save",
        ) as HTMLButtonElement
      ).click();
      await flushPromises();
    };
    await openEdit();
    const editor = w.findComponent(CodeTextEditor);
    expect(editor.props("value")).toContain('"big": 9223372036854775809');
    expect(editor.props("value")).toContain('"huge": 1e400');
    await save();
    expect(posts).toEqual([]);

    await openEdit();
    const edited = '{"big": 9223372036854775811, "n": null}';
    w.findComponent(CodeTextEditor).vm.$emit("update:value", edited);
    await save();
    expect(posts).toHaveLength(1);
    expect(JSON.stringify(posts[0])).toContain(
      JSON.stringify({ doc: { $json: edited } }),
    );
    w.unmount();
  });

  it("filters server-side and resets the list", async () => {
    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "docker.container.list" },
        config: { columns },
      },
    });
    await flushPromises();
    await w.find('input[type="search"]').setValue("beta");
    await vi.waitFor(() => expect(w.findAll("tbody tr")).toHaveLength(1));
    expect(w.text()).toContain("beta");
  });

  it("restores filter, sort, and page after the table is remounted", async () => {
    const urls: string[] = [];
    installFetch((url) => {
      urls.push(url);
      const u = new URL(url, "http://h");
      const filter = u.searchParams.get("filter");
      const sort = u.searchParams.get("sort");
      const cursor = u.searchParams.get("cursor");
      if (filter === "beta" && sort === "-name" && cursor === "2") {
        return {
          body: { items: [row("b2", "beta-2")], nextCursor: "", total: 2 },
        };
      }
      if (filter === "beta")
        return {
          body: { items: [row("b", "beta")], nextCursor: "", total: 1 },
        };
      return {
        body: {
          items: [row("a", "alpha"), row("b", "beta")],
          nextCursor: "",
          total: 2,
        },
      };
    });
    const props = {
      connectionId: "c1",
      source: { routeId: "docker.container.list" },
      config: { columns },
    };
    const first = mount(TablePanel, { props });
    await flushPromises();

    await first.find('input[type="search"]').setValue("beta");
    await vi.waitFor(() => expect(first.findAll("tbody tr")).toHaveLength(1));
    const head = first.findComponent({ name: "GridHead" });
    head.vm.$emit("sort", "name", false);
    await flushPromises();
    head.vm.$emit("sort", "name", false);
    await flushPromises();
    head.vm.$emit("sort", "state", true);
    await flushPromises();
    first.findComponent({ name: "Paginator" }).vm.$emit("page", {
      first: 2,
      rows: 100,
    });
    await flushPromises();
    first.unmount();

    const second = mount(TablePanel, { props });
    await flushPromises();

    expect(second.find('input[type="search"]').element).toHaveProperty(
      "value",
      "beta",
    );
    expect(second.findComponent({ name: "GridHead" }).props("sort")).toEqual([
      { field: "name", desc: true },
      { field: "state", desc: false },
    ]);
    const dt = second.findComponent({ name: "Paginator" });
    expect(urls.at(-1)).toContain("sort=-name&sort=state");
    expect(dt.props("first")).toBe(2);
    expect(dt.props("rows")).toBe(100);
    expect(urls.at(-1)).toContain("filter=beta");
    expect(urls.at(-1)).toContain("sort=-name");
    expect(urls.at(-1)).toContain("cursor=2");
    expect(urls.at(-1)).toContain("limit=100");
    second.unmount();
  });

  it("follows the density and default page size preferences until a table picks its own", async () => {
    const urls: string[] = [];
    installFetch((url) => {
      urls.push(url);
      return {
        body: { items: [row("a", "alpha")], nextCursor: "", total: 1 },
      };
    });
    const prefs = usePreferencesState();
    prefs.update({ density: "comfortable", defaultPageSize: 50 });
    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "docker.container.list" },
        config: { columns },
      },
    });
    await flushPromises();
    expect(urls.at(-1)).toContain("limit=50");

    prefs.update({ density: "compact", defaultPageSize: 100 });
    await flushPromises();
    const dt = w.findComponent({ name: "Paginator" });
    expect(dt.props("rows")).toBe(100);
    expect(urls.at(-1)).toContain("limit=100");
    expect(
      w.find('[data-test="table-density"]').attributes("aria-pressed"),
    ).toBe("true");

    dt.vm.$emit("page", { first: 0, rows: 25 });
    await flushPromises();
    prefs.update({ defaultPageSize: 250 });
    await flushPromises();
    expect(dt.props("rows")).toBe(25);
    prefs.reset();
    w.unmount();
  });

  it("emits the full row on click", async () => {
    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "docker.container.list" },
        config: { columns },
      },
    });
    await flushPromises();
    await w.find("tbody tr").trigger("click");
    const ev = w.emitted("select");
    expect(ev).toBeTruthy();
    expect(rowRef(ev?.[0][0] as Row)?.uid).toBe("a");
  });

  it("renders declarative table and row actions", async () => {
    const calls: string[] = [];
    vi.unstubAllGlobals();
    installFetch((url, init) => {
      calls.push(url);
      if (init?.method === "POST")
        return { body: { ok: true, output: "ran command" } };
      return {
        body: {
          items: [row("s1", "disk usage")],
          nextCursor: "",
          total: 1,
        },
      };
    });
    const create: Action = {
      id: "snippet.create",
      label: "New snippet",
      routeId: "ssh.snippet.create",
      method: "POST",
      risk: RiskLevel.Write,
      requiresConfirm: false,
    };
    const run: Action = {
      id: "snippet.run",
      label: "Run",
      routeId: "ssh.snippet.run",
      method: "POST",
      params: { id: "${resource.uid}" },
      risk: RiskLevel.Privileged,
      requiresConfirm: true,
      confirmText: "Run it?",
    };
    const w = mount(TablePanel, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        source: { routeId: "ssh.snippet.list" },
        config: {
          columns,
          actionIds: ["snippet.create"],
          rowActionIds: ["snippet.run"],
        },
        actions: [create, run],
      },
    });
    await flushPromises();
    expect(w.text()).toContain("New snippet");
    expect(w.text()).not.toContain("Run");

    await w.find("tbody tr").trigger("click");
    await flushPromises();
    expect(w.text()).toContain("Run");
    await w
      .findAll("button")
      .find((b) => b.text() === "Run")!
      .trigger("click");
    await flushPromises();
    const typed = document.body.querySelector(
      '[role="dialog"] input',
    ) as HTMLInputElement;
    typed.value = "disk usage";
    typed.dispatchEvent(new Event("input"));
    await flushPromises();
    (
      [...document.body.querySelectorAll('[role="dialog"] button')].find(
        (b) => b.textContent?.trim() === "Run",
      ) as HTMLButtonElement
    ).click();
    await flushPromises();

    expect(calls.some((url) => url.includes("p.id=s1"))).toBe(true);
    expect(document.body.textContent).toContain("ran command");
    expect(w.emitted("actionDone")?.[0]).toEqual([
      run,
      { ok: true, output: "ran command" },
    ]);
    w.unmount();
  });

  it("loads editable columns from a source when the table is empty", async () => {
    const calls: string[] = [];
    vi.unstubAllGlobals();
    installFetch((url) => {
      calls.push(url);
      if (url.includes("db.table.columns")) {
        return {
          body: {
            items: [
              { name: "id", nullable: false, editable: true, editor: "text" },
              { name: "name", nullable: true, editable: true, editor: "text" },
            ],
            nextCursor: "",
            total: 2,
          },
        };
      }
      return { body: { items: [], nextCursor: "", total: 0 } };
    });

    const w = mount(TablePanel, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        source: { routeId: "db.table.rows" },
        config: {
          editable: true,
          insert: { routeId: "db.row.insert", method: "POST" },
          columnsSource: { routeId: "db.table.columns" },
        },
      },
    });
    await flushPromises();

    const add = bodyButton("Add row")!;
    expect(add.disabled).toBe(false);
    expect(calls.some((url) => url.includes("db.table.columns"))).toBe(true);

    add.click();
    await flushPromises();
    expect(document.body.textContent).toContain("id");
    expect(document.body.textContent).toContain("name");
    w.unmount();
  });

  it("derives add-row inputs from each column's data type", async () => {
    vi.unstubAllGlobals();
    installFetch((url) => {
      if (url.includes("db.table.columns")) {
        return {
          body: {
            items: [
              {
                name: "id",
                type: "bigint unsigned",
                columnType: "number",
                nullable: false,
                editable: true,
              },
              {
                name: "active",
                type: "tinyint(1)",
                columnType: "bool",
                nullable: true,
                editable: true,
              },
              {
                name: "label",
                type: "text",
                nullable: true,
                editable: true,
                editor: "text",
              },
            ],
            nextCursor: "",
            total: 3,
          },
        };
      }
      return { body: { items: [], nextCursor: "", total: 0 } };
    });

    const w = mount(TablePanel, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        source: { routeId: "db.table.rows" },
        config: {
          editable: true,
          insert: { routeId: "db.row.insert", method: "POST" },
          columnsSource: { routeId: "db.table.columns" },
        },
      },
    });
    await flushPromises();

    bodyButton("Add row")!.click();
    await flushPromises();
    expect(w.findComponent({ name: "ToggleSwitch" }).exists()).toBe(true);
    expect(w.findComponent({ name: "InputNumber" }).exists()).toBe(false);
    expect(
      document.body.querySelector('input[inputmode="decimal"]'),
    ).not.toBeNull();
    w.unmount();
  });

  it("inserts bigint and numeric values digit for digit and rejects non-numbers", async () => {
    vi.unstubAllGlobals();
    const posted: unknown[] = [];
    installFetch((url, init) => {
      if (init?.method === "POST") {
        posted.push(JSON.parse(String(init.body)));
        return { body: { ok: true } };
      }
      if (url.includes("db.table.columns")) {
        return {
          body: {
            items: [
              { name: "id", columnType: "number", editable: true },
              { name: "price", columnType: "number", editable: true },
              { name: "qty", columnType: "number", editable: true },
            ],
            nextCursor: "",
            total: 3,
          },
        };
      }
      return { body: { items: [], nextCursor: "", total: 0 } };
    });
    const w = mount(TablePanel, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        source: { routeId: "db.table.rows" },
        config: {
          editable: true,
          insert: { routeId: "db.row.insert", method: "POST" },
          columnsSource: { routeId: "db.table.columns" },
        },
      },
    });
    await flushPromises();
    bodyButton("Add row")!.click();
    await flushPromises();
    const inputs = [
      ...document.body.querySelectorAll<HTMLInputElement>(
        'input[inputmode="decimal"]',
      ),
    ];
    expect(inputs).toHaveLength(3);
    const type = async (el: HTMLInputElement, text: string) => {
      el.value = text;
      el.dispatchEvent(new Event("input"));
      await flushPromises();
    };
    await type(inputs[0]!, "9007199254740993");
    await type(inputs[1]!, "12345678901234567890.123456789");
    await type(inputs[2]!, "12abc");
    const save = () =>
      [...document.body.querySelectorAll<HTMLButtonElement>("button")]
        .filter((b) => b.textContent?.trim() === "Add row")
        .at(-1)!
        .click();
    save();
    await flushPromises();
    expect(posted).toHaveLength(0);
    expect(inputs[2]!.getAttribute("aria-invalid")).toBe("true");
    expect(document.body.textContent).toContain("Must be a number.");

    await type(inputs[2]!, "7");
    save();
    await flushPromises();
    expect(posted).toHaveLength(1);
    expect(JSON.stringify(posted[0])).toContain(
      '"values":{"id":"9007199254740993","price":"12345678901234567890.123456789","qty":7}',
    );
    w.unmount();
  });

  it("keeps NULL, empty string, false and big integers distinct", async () => {
    vi.unstubAllGlobals();
    installFetch((url) => {
      if (url.includes("db.table.columns")) {
        return {
          body: {
            items: [
              { name: "id", columnType: "number", nullable: false },
              { name: "note", columnType: "text", nullable: true },
              { name: "other", columnType: "text", nullable: true },
              { name: "flag", columnType: "bool", nullable: true },
              { name: "d", columnType: "datetime", nullable: true },
            ],
            nextCursor: "",
            total: 5,
          },
        };
      }
      return {
        body: {
          items: [
            {
              id: "9007199254740993",
              note: null,
              other: "",
              flag: false,
              d: "2024-03-01",
            },
          ],
          nextCursor: "",
          total: 1,
        },
      };
    });
    const w = mount(TablePanel, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        source: { routeId: "db.table.rows" },
        config: { columnsSource: { routeId: "db.table.columns" } },
      },
    });
    await flushPromises();
    const values = w.findAll('[data-test="table-cell-value"]');
    for (const v of values) await v.trigger("mouseover");
    const cells = values.map((c) => [c.text(), c.attributes("title")]);
    expect(cells).toEqual([
      ["9007199254740993", undefined],
      ["NULL", undefined],
      ["", "Empty string"],
      ["false", undefined],
      ["2024-03-01", undefined],
    ]);
    w.unmount();
  });

  it("confirms direct row deletes with the app dialog", async () => {
    const nativeConfirm = vi.fn();
    const calls: { url: string; method: string; body: unknown }[] = [];
    let deleted = false;
    vi.unstubAllGlobals();
    vi.stubGlobal("confirm", nativeConfirm);
    installFetch((url, init) => {
      if (init?.method === "DELETE") {
        calls.push({
          url,
          method: init.method,
          body: init.body ? JSON.parse(init.body as string) : undefined,
        });
        deleted = true;
        return { body: { ok: true } };
      }
      return {
        body: {
          items: deleted ? [row("b", "beta")] : [row("a", "alpha")],
          nextCursor: "",
          total: deleted ? 1 : 2,
        },
      };
    });

    const w = mount(TablePanel, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        source: { routeId: "db.table.rows" },
        config: {
          columns,
          editable: true,
          rowKey: ["name"],
          delete: { routeId: "db.row.delete", method: "DELETE" as const },
        },
      },
    });
    await flushPromises();

    const delBtn = [...document.body.querySelectorAll("button")].find((b) =>
      b.getAttribute("aria-label")?.includes("Delete"),
    ) as HTMLButtonElement;
    delBtn.click();
    await flushPromises();

    expect(nativeConfirm).not.toHaveBeenCalled();
    expect(document.body.textContent).toContain("Delete this row?");
    expect(document.body.textContent).toContain(
      "This change is permanent and cannot be undone.",
    );

    bodyButton("Delete")!.click();
    await flushPromises();

    expect(calls).toEqual([
      {
        url: expect.stringContaining("db.row.delete"),
        method: "DELETE",
        body: { key: { name: "alpha" } },
      },
    ]);
    expect(w.text()).not.toContain("alpha");
    expect(w.text()).toContain("beta");
    w.unmount();
  });
});

describe("TablePanel staged edits", () => {
  type Call = { url: string; method: string; body: unknown };

  const stagedConfig = {
    columns: editableColumns,
    editable: true,
    stagedEdits: true,
    rowKey: ["name"],
    insert: { routeId: "db.row.insert", method: "POST" as const },
    update: { routeId: "db.row.update", method: "POST" as const },
    delete: { routeId: "db.row.delete", method: "POST" as const },
  };

  function mountStaged() {
    const calls: Call[] = [];
    vi.unstubAllGlobals();
    installFetch((url, init) => {
      if (init?.method === "POST") {
        calls.push({
          url,
          method: "POST",
          body: init.body ? JSON.parse(init.body as string) : undefined,
        });
        return { body: { ok: true } };
      }
      return {
        body: {
          items: [row("a", "alpha"), row("b", "beta")],
          nextCursor: "",
          total: 2,
        },
      };
    });
    const w = mount(TablePanel, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        source: { routeId: "db.table.rows" },
        config: stagedConfig,
      },
    });
    return { w, calls };
  }

  function mountStagedWithConfirm() {
    const calls: Call[] = [];
    let listCalls = 0;
    vi.unstubAllGlobals();
    installFetch((url, init) => {
      if (init?.method === "POST") {
        calls.push({
          url,
          method: "POST",
          body: init.body ? JSON.parse(init.body as string) : undefined,
        });
        return { body: { ok: true } };
      }
      listCalls += 1;
      return {
        body: {
          items:
            listCalls === 1
              ? [row("a", "alpha"), row("b", "beta")]
              : [row("c", "gamma")],
          nextCursor: "",
          total: listCalls === 1 ? 2 : 1,
        },
      };
    });
    const host = document.createElement("div");
    document.body.appendChild(host);
    const w = mount(
      {
        render: () =>
          h("div", [
            h(TablePanel, {
              connectionId: "c1",
              source: { routeId: "db.table.rows" },
              config: stagedConfig,
            }),
            h(ConfirmDialog),
          ]),
      },
      { attachTo: host },
    );
    return { w, calls };
  }

  function editCell(
    w: ReturnType<typeof mount>,
    index: number,
    field: string,
    newValue: unknown,
  ) {
    const body = w.findComponent({ name: "GridBody" });
    const row = (body.props("rows") as Record<string, unknown>[])[index];
    const col = (body.props("columns") as { key: string }[]).find(
      (c) => c.key === field,
    )!;
    const g = body.findComponent({ name: "GridRow" }).vm as unknown as {
      g: {
        editor: {
          start: (r: unknown, c: unknown) => void;
          draft: { value: unknown };
          complete: () => Promise<void>;
        };
      };
    };
    g.g.editor.start(row, col);
    g.g.editor.draft.value = newValue;
    void g.g.editor.complete();
  }

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  it("buffers a cell edit and commits it through the update route", async () => {
    const { w, calls } = mountStaged();
    await flushPromises();

    editCell(w, 0, "state", "stopped");
    await flushPromises();
    expect(calls).toHaveLength(0); // nothing sent yet
    expect(w.text()).toContain("1 unsaved change");

    bodyButton("Commit")!.click();
    await flushPromises();

    const update = calls.find((c) => c.url.includes("db.row.update"));
    expect(update?.body).toEqual({
      key: { name: "alpha" },
      values: { state: "stopped" },
    });
    expect(w.text()).not.toContain("unsaved");
    w.unmount();
  });

  it("discards buffered edits and restores the original value", async () => {
    const { w, calls } = mountStaged();
    await flushPromises();

    editCell(w, 0, "state", "stopped");
    await flushPromises();
    expect(w.text()).toContain("stopped");

    bodyButton("Discard")!.click();
    await flushPromises();
    expect(calls).toHaveLength(0);
    expect(w.text()).not.toContain("unsaved");
    expect(w.text()).toContain("running");
    expect(w.text()).not.toContain("stopped");
    w.unmount();
  });

  it("commits a staged delete through the delete route", async () => {
    const { w, calls } = mountStaged();
    await flushPromises();

    const delBtn = [...document.body.querySelectorAll("button")].find((b) =>
      b.getAttribute("aria-label")?.includes("Delete"),
    ) as HTMLButtonElement;
    delBtn.click();
    await flushPromises();
    expect(calls).toHaveLength(0);
    expect(w.text()).toContain("1 unsaved change");

    bodyButton("Commit")!.click();
    await flushPromises();
    const del = calls.find((c) => c.url.includes("db.row.delete"));
    expect(del?.body).toEqual({ key: { name: "alpha" } });
    w.unmount();
  });

  it("asks once for the typed name before committing through a privileged route", async () => {
    seedConnection({ privilegedRoutes: ["db.row.delete"] });
    const { w, calls } = mountStaged();
    await flushPromises();
    for (const b of [...document.body.querySelectorAll("button")].filter((b) =>
      b.getAttribute("aria-label")?.includes("Delete"),
    ))
      (b as HTMLButtonElement).click();
    await flushPromises();

    bodyButton("Commit")!.click();
    await flushPromises();
    expect(calls).toHaveLength(0);
    const dialogs = document.body.querySelectorAll('[role="dialog"]');
    expect(dialogs).toHaveLength(1);
    expect(dialogs[0].textContent).toContain("Commit prod");

    const typed = dialogs[0].querySelector("input") as HTMLInputElement;
    typed.value = "prod";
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
    expect(calls.filter((c) => c.url.includes("db.row.delete"))).toHaveLength(
      2,
    );
    w.unmount();
  });

  it("offers no editing until the connection's projection is known", async () => {
    useConnectionsStore().projections = {};
    const { w } = mountStaged();
    await flushPromises();
    const deletes = [...document.body.querySelectorAll("button")].filter((b) =>
      b.getAttribute("aria-label")?.includes("Delete"),
    );
    expect(deletes).toHaveLength(0);
    expect(bodyButton("Add row")).toBeUndefined();
    w.unmount();
  });

  it("keeps staged edits when pagination is canceled", async () => {
    const { w } = mountStagedWithConfirm();
    await flushPromises();

    editCell(w, 0, "state", "stopped");
    await flushPromises();
    w.findComponent({ name: "Paginator" }).vm.$emit("page", {
      first: 50,
      rows: 50,
    });
    await flushPromises();
    bodyButton("Keep editing")!.click();
    await flushPromises();

    expect(w.text()).toContain("1 unsaved change");
    expect(w.text()).toContain("alpha");
    expect(w.text()).not.toContain("gamma");
    w.unmount();
  });

  it("discards staged edits before pagination", async () => {
    const { w } = mountStagedWithConfirm();
    await flushPromises();

    editCell(w, 0, "state", "stopped");
    await flushPromises();
    w.findComponent({ name: "Paginator" }).vm.$emit("page", {
      first: 50,
      rows: 50,
    });
    await flushPromises();
    bodyButton("Discard changes")!.click();
    await flushPromises();

    expect(w.text()).not.toContain("unsaved");
    expect(w.text()).toContain("gamma");
    w.unmount();
  });

  it("requests the declared defaultSort on first load", async () => {
    const fetchFn = installFetch(() => ({
      body: { items: [row("a", "alpha")], nextCursor: "", total: 1 },
    }));
    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "server_monitor.processes" },
        config: { columns, defaultSort: { field: "cpuPct", desc: true } },
      },
    });
    await flushPromises();
    const url = fetchFn.mock.calls[0]?.[0] as string;
    expect(url).toContain("sort=-cpuPct");
    w.unmount();
  });

  it("formats percent columns with fixed precision", async () => {
    installFetch(() => ({
      body: {
        items: [
          { [ROW_REF]: { kind: "p", name: "x", uid: "x" }, cpuPct: 12.3456 },
        ],
        nextCursor: "",
        total: 1,
      },
    }));
    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "server_monitor.processes" },
        config: {
          columns: [
            { key: "cpuPct", label: "CPU", type: "percent", precision: 1 },
          ],
        },
      },
    });
    await flushPromises();
    expect(w.find('[data-test="table-cell-value"]').text()).toBe("12.3%");
    w.unmount();
  });

  it("shows numeric flags in bool columns as true or false", async () => {
    installFetch(() => ({
      body: {
        items: [
          { name: "a", nullable: 1 },
          { name: "b", nullable: 0 },
          { name: "c", nullable: true },
        ],
        nextCursor: "",
        total: 3,
      },
    }));
    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "mysql.columns.list" },
        config: {
          columns: [
            { key: "name", label: "Name" },
            { key: "nullable", label: "Nullable", type: "bool" },
          ],
        },
      },
    });
    await flushPromises();
    const cells = w
      .findAll("tbody tr")
      .map((r) => r.findAll("td[data-col]").at(-1)?.text());
    expect(cells).toEqual(["true", "false", "true"]);
    expect(
      w.findAll("tbody [data-bool]").map((b) => b.attributes("data-value")),
    ).toEqual(["true", "false", "true"]);
    w.unmount();
  });

  it("names a bool column's values with its declared labels", async () => {
    installFetch(() => ({
      body: {
        items: [
          { name: "hstore", installed: true },
          { name: "cube", installed: false },
        ],
        nextCursor: "",
        total: 2,
      },
    }));
    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "db.extensions.list" },
        config: {
          columns: [
            { key: "name", label: "Name" },
            {
              key: "installed",
              label: "Installed",
              type: "bool",
              boolLabels: ["Installed", "Not installed"],
            },
          ],
        },
      },
    });
    await flushPromises();
    expect(
      w.findAll("tbody [data-bool]").map((b) => b.find(".sr-only").text()),
    ).toEqual(["Installed", "Not installed"]);
    w.unmount();
  });

  it("formats duration columns from seconds", async () => {
    installFetch(() => ({
      body: {
        items: [
          {
            [ROW_REF]: { kind: "qemu", name: "Win11", uid: "100" },
            uptime: 3_093_695,
          },
        ],
        nextCursor: "",
        total: 1,
      },
    }));
    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "proxmox.qemu.list" },
        config: {
          columns: [
            { key: "name", label: "Name" },
            { key: "uptime", label: "Uptime", type: "duration" },
          ],
        },
      },
    });
    await flushPromises();
    expect(w.text()).toContain("35d 19h");
    w.unmount();
  });

  it("updates relative-time columns without refetching rows", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-06-05T12:00:00Z"));
    let calls = 0;
    installFetch(() => {
      calls += 1;
      return {
        body: {
          items: [
            {
              _id: "pod-1",
              name: "web",
              age: "2026-06-05T11:59:30Z",
            },
          ],
          nextCursor: "",
          total: 1,
        },
      };
    });
    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "kubernetes.resource.list" },
        config: {
          columns: [
            { key: "name", label: "Name" },
            { key: "age", label: "Age", type: "relative_time" },
          ],
        },
      },
    });
    await flushPromises();
    expect(w.text()).toContain("30s");

    await vi.advanceTimersByTimeAsync(30_000);
    await flushPromises();
    expect(w.text()).toContain("1m");
    expect(calls).toBe(1);
    w.unmount();
  });

  it("polls the current page on refreshIntervalMs and replaces rows in place", async () => {
    vi.useFakeTimers();
    let calls = 0;
    installFetch(() => {
      calls += 1;
      return {
        body: {
          items: [row("a", calls === 1 ? "alpha" : "alpha-refreshed")],
          nextCursor: "",
          total: 1,
        },
      };
    });
    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "server_monitor.processes" },
        config: { columns, refreshIntervalMs: 1000 },
      },
    });
    await flushPromises();
    expect(calls).toBe(1);
    expect(w.text()).toContain("alpha");

    await vi.advanceTimersByTimeAsync(1000);
    expect(calls).toBe(2);
    expect(w.text()).toContain("alpha-refreshed");
    w.unmount();
  });

  it("tints rows a live refresh changed, then fades them back", async () => {
    vi.useFakeTimers();
    let calls = 0;
    installFetch(() => {
      calls += 1;
      return {
        body: {
          items: [
            row("a", "alpha", calls === 1 ? "running" : "exited"),
            row("b", "beta"),
          ],
          nextCursor: "",
          total: 2,
        },
      };
    });
    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "server_monitor.processes" },
        config: { columns, refreshIntervalMs: 1000 },
      },
    });
    await flushPromises();
    const tinted = () =>
      w.findAll("tbody tr").map((tr) => tr.classes().includes("bg-amber-50"));
    expect(tinted()).toEqual([false, false]);
    await vi.advanceTimersByTimeAsync(1000);
    expect(tinted()).toEqual([true, false]);
    await vi.advanceTimersByTimeAsync(1700);
    expect(tinted()).toEqual([false, false]);
    w.unmount();
  });

  it("keeps existing rows visible when refresh fails", async () => {
    let calls = 0;
    installFetch(() => {
      calls += 1;
      if (calls === 1) {
        return {
          body: {
            items: [row("a", "alpha")],
            nextCursor: "",
            total: 1,
          },
        };
      }
      return {
        status: 500,
        body: { error: "refresh failed" },
      };
    });
    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "server_monitor.processes" },
        config: { columns },
      },
    });
    await flushPromises();
    expect(w.text()).toContain("alpha");

    await w
      .findAll("button")
      .find((button) => button.text().includes("Refresh"))!
      .trigger("click");
    await flushPromises();

    expect(w.text()).toContain("alpha");
    expect(w.text()).toContain("refresh failed");
    expect(w.find('[data-test="skeleton-list"]').exists()).toBe(false);
    w.unmount();
  });

  it("opens the detail dialog from the details icon when rowClick is detail", async () => {
    installFetch(() => ({
      body: {
        items: [{ _id: "p1", name: "nginx", cpuPct: 12.34 }],
        nextCursor: "",
        total: 1,
      },
    }));
    const w = mount(TablePanel, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        source: { routeId: "server_monitor.processes" },
        config: {
          columns: [
            { key: "name", label: "Name" },
            { key: "cpuPct", label: "CPU", type: "percent", precision: 1 },
          ],
          rowClick: "detail",
        },
      },
    });
    await flushPromises();
    const detailsBtn = [...document.body.querySelectorAll("button")].find(
      (b) => b.getAttribute("aria-label") === "View details",
    ) as HTMLButtonElement;
    expect(detailsBtn).toBeTruthy();
    detailsBtn.click();
    await flushPromises();
    expect(document.body.textContent).toContain("12.3%");
    w.unmount();
  });

  it("opens the dialog on row-body click when rowClick is detail", async () => {
    installFetch(() => ({
      body: {
        items: [{ _id: "p1", name: "nginx", cpuPct: 5 }],
        nextCursor: "",
        total: 1,
      },
    }));
    const w = mount(TablePanel, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        source: { routeId: "server_monitor.processes" },
        config: {
          columns: [{ key: "name", label: "Name" }],
          rowClick: "detail",
        },
      },
    });
    await flushPromises();
    await w.find("tbody tr").trigger("click");
    await flushPromises();
    expect(w.emitted("select")).toBeFalsy();
    expect(document.body.textContent).toContain("nginx");
    w.unmount();
  });

  it("opens the dialog via keyboard on a clickable row", async () => {
    installFetch(() => ({
      body: {
        items: [{ _id: "p1", name: "nginx", cpuPct: 5 }],
        nextCursor: "",
        total: 1,
      },
    }));
    const w = mount(TablePanel, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        source: { routeId: "server_monitor.processes" },
        config: {
          columns: [{ key: "name", label: "Name" }],
          rowClick: "detail",
        },
      },
    });
    await flushPromises();
    const tr = w.find("tbody tr");
    // PT merge must keep the preset row styling, not clobber it.
    expect(tr.classes()).toContain("cursor-pointer");
    const cell = tr.find("td[data-col]");
    expect(cell.attributes("tabindex")).toBe("0");
    (cell.element as HTMLElement).focus();
    await cell.trigger("keydown", { key: "Enter" });
    await flushPromises();
    expect(w.emitted("select")).toBeFalsy();
    expect(document.body.textContent).toContain("nginx");
    w.unmount();
  });

  it("pauses live polling while deactivated under KeepAlive", async () => {
    vi.useFakeTimers();
    let calls = 0;
    installFetch(() => {
      calls += 1;
      return {
        body: { items: [{ _id: "a", name: "x" }], nextCursor: "", total: 1 },
      };
    });
    const Parent = defineComponent({
      props: { show: { type: Boolean, default: true } },
      setup(p) {
        return () =>
          h(KeepAlive, () =>
            p.show
              ? h(TablePanel, {
                  connectionId: "c1",
                  source: { routeId: "server_monitor.processes" },
                  config: {
                    columns: [{ key: "name", label: "Name" }],
                    refreshIntervalMs: 1000,
                  },
                })
              : null,
          );
      },
    });
    const w = mount(Parent, { props: { show: true } });
    await flushPromises();
    expect(calls).toBe(1); // initial load
    await vi.advanceTimersByTimeAsync(1000);
    expect(calls).toBe(2); // polls while visible/active

    await w.setProps({ show: false }); // deactivate (kept alive, not unmounted)
    await flushPromises();
    await vi.advanceTimersByTimeAsync(3000);
    expect(calls).toBe(2); // paused — no background polling

    await w.setProps({ show: true }); // reactivate
    await flushPromises();
    expect(calls).toBe(3); // immediate catch-up refresh
    w.unmount();
  });

  it("pauses live watch sockets while deactivated under KeepAlive", async () => {
    const sockets: FakeSocket[] = [];
    vi.stubGlobal(
      "WebSocket",
      class extends FakeSocket {
        constructor() {
          super();
          sockets.push(this);
        }
      },
    );
    installFetch((url) => {
      if (url.endsWith("/tickets")) return { body: { ticket: "t1" } };
      return {
        body: { items: [{ _id: "a", name: "x" }], nextCursor: "", total: 1 },
      };
    });

    const Parent = defineComponent({
      props: { show: { type: Boolean, default: true } },
      setup(p) {
        return () =>
          h(KeepAlive, () =>
            p.show
              ? h(TablePanel, {
                  connectionId: "c1",
                  source: { routeId: "server_monitor.processes" },
                  config: {
                    columns: [{ key: "name", label: "Name" }],
                    watch: { routeId: "server_monitor.processes.watch" },
                  },
                })
              : null,
          );
      },
    });
    const w = mount(Parent, { props: { show: true } });
    await flushPromises();
    expect(sockets).toHaveLength(1);
    expect(sockets[0].closed).toBe(false);

    await w.setProps({ show: false });
    await flushPromises();
    expect(sockets[0].closed).toBe(true);

    await w.setProps({ show: true });
    await flushPromises();
    expect(sockets).toHaveLength(2);
    expect(sockets[1].closed).toBe(false);

    w.unmount();
  });

  it("refreshes from the server instead of applying watch rows outside the active filter", async () => {
    const sockets: FakeSocket[] = [];
    const urls: string[] = [];
    vi.stubGlobal(
      "WebSocket",
      class extends FakeSocket {
        constructor() {
          super();
          sockets.push(this);
        }
      },
    );
    installFetch((url) => {
      urls.push(url);
      if (url.endsWith("/tickets")) return { body: { ticket: "t1" } };
      const u = new URL(url, "http://h");
      if (u.searchParams.get("filter") === "beta") {
        return {
          body: { items: [row("b", "beta")], nextCursor: "", total: 1 },
        };
      }
      return {
        body: {
          items: [row("a", "alpha"), row("b", "beta")],
          nextCursor: "",
          total: 2,
        },
      };
    });

    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "kubernetes.resource.list" },
        config: {
          columns,
          watch: { routeId: "kubernetes.resource.watch" },
        },
      },
    });
    await flushPromises();
    expect(sockets).toHaveLength(1);

    await w.find('input[type="search"]').setValue("beta");
    await vi.waitFor(() => {
      expect(w.text()).toContain("beta");
      expect(w.text()).not.toContain("alpha");
    });

    sockets[0].emit("message", {
      data: JSON.stringify({
        type: "added",
        ref: { kind: "pod", name: "alpha-live", uid: "a-live" },
        resource: row("a-live", "alpha-live"),
      }),
    });
    await vi.waitFor(() =>
      expect(
        urls.filter((url) => url.includes("filter=beta")).length,
      ).toBeGreaterThan(1),
    );
    await flushPromises();
    expect(w.text()).toContain("beta");
    expect(w.text()).not.toContain("alpha-live");
    w.unmount();
  });

  it("keeps a row deleted while its page was loading off the table", async () => {
    const sockets: FakeSocket[] = [];
    vi.stubGlobal(
      "WebSocket",
      class extends FakeSocket {
        constructor() {
          super();
          sockets.push(this);
        }
      },
    );
    let release: (() => void) | undefined;
    let lists = 0;
    vi.stubGlobal("fetch", async (input: RequestInfo | URL) => {
      const url = String(input);
      const json = (body: unknown) =>
        new Response(JSON.stringify(body), {
          headers: { "Content-Type": "application/json" },
        });
      if (url.endsWith("/tickets")) return json({ ticket: "t1" });
      // The second listing is taken before the delete but lands after it.
      if (++lists > 1) await new Promise<void>((r) => (release = r));
      return json({
        items: [row("a", "alpha"), row("b", "beta")],
        nextCursor: "",
        total: 2,
      });
    });

    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "kubernetes.resource.list" },
        config: { columns, watch: { routeId: "kubernetes.resource.watch" } },
      },
    });
    await flushPromises();
    expect(w.text()).toContain("beta");

    await w
      .findAll("button")
      .find((button) => button.text().includes("Refresh"))!
      .trigger("click");
    await flushPromises();
    expect(release).toBeDefined();

    sockets.at(-1)!.emit("message", {
      data: JSON.stringify({
        type: "deleted",
        ref: { kind: "pod", name: "beta", uid: "b" },
      }),
    });
    await vi.waitFor(() => expect(w.text()).not.toContain("beta"));
    release!();
    await flushPromises();
    // Watch events apply on the next animation frame.
    await new Promise((r) => requestAnimationFrame(r));
    await flushPromises();

    expect(w.text()).toContain("alpha");
    expect(w.text()).not.toContain("beta");
    w.unmount();
  });

  it("relists when its watch socket reopens after a drop", async () => {
    const sockets: FakeSocket[] = [];
    vi.stubGlobal(
      "WebSocket",
      class extends FakeSocket {
        constructor() {
          super();
          sockets.push(this);
        }
      },
    );
    const urls: string[] = [];
    installFetch((url) => {
      urls.push(url);
      if (url.endsWith("/tickets")) return { body: { ticket: "t1" } };
      return {
        body: { items: [row("a", "alpha")], nextCursor: "", total: 1 },
      };
    });
    const lists = () => urls.filter((u) => !u.endsWith("/tickets")).length;

    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "kubernetes.resource.list" },
        config: { columns, watch: { routeId: "kubernetes.resource.watch" } },
      },
    });
    await flushPromises();
    expect(sockets).toHaveLength(1);
    sockets[0].emit("open", {});
    const before = lists();

    sockets[0].emit("close", {});
    await vi.waitFor(() => expect(sockets).toHaveLength(2), {
      timeout: 4_000,
    });
    await flushPromises();
    expect(lists()).toBe(before);
    sockets[1].emit("open", {});
    await vi.waitFor(() => expect(lists()).toBe(before + 1));
    w.unmount();
  });

  it("relists once a fetch in flight lands when its socket reopens mid-fetch", async () => {
    const sockets: FakeSocket[] = [];
    vi.stubGlobal(
      "WebSocket",
      class extends FakeSocket {
        constructor() {
          super();
          sockets.push(this);
        }
      },
    );
    let release: (() => void) | undefined;
    let lists = 0;
    vi.stubGlobal("fetch", async (input: RequestInfo | URL) => {
      const json = (body: unknown) =>
        new Response(JSON.stringify(body), {
          headers: { "Content-Type": "application/json" },
        });
      if (String(input).endsWith("/tickets")) return json({ ticket: "t1" });
      if (++lists === 2) await new Promise<void>((r) => (release = r));
      return json({ items: [row("a", "alpha")], nextCursor: "", total: 1 });
    });

    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "kubernetes.resource.list" },
        config: { columns, watch: { routeId: "kubernetes.resource.watch" } },
      },
    });
    await flushPromises();
    sockets[0].emit("open", {});
    await w
      .findAll("button")
      .find((button) => button.text().includes("Refresh"))!
      .trigger("click");
    await flushPromises();
    expect(release).toBeDefined();

    sockets[0].emit("close", {});
    await vi.waitFor(() => expect(sockets).toHaveLength(2), {
      timeout: 4_000,
    });
    sockets[1].emit("open", {});
    await vi.waitFor(() => expect(lists).toBe(2));

    release!();
    await vi.waitFor(() => expect(lists).toBe(3));
    w.unmount();
  });

  it("relists on first open once its synced watch reports live, not on socket open", async () => {
    const sockets: FakeSocket[] = [];
    vi.stubGlobal(
      "WebSocket",
      class extends FakeSocket {
        constructor() {
          super();
          sockets.push(this);
        }
      },
    );
    let lists = 0;
    vi.stubGlobal("fetch", async (input: RequestInfo | URL) => {
      const json = (body: unknown) =>
        new Response(JSON.stringify(body), {
          headers: { "Content-Type": "application/json" },
        });
      if (String(input).endsWith("/tickets")) return json({ ticket: "t1" });
      lists++;
      const items =
        lists === 1
          ? [row("a", "alpha")]
          : [row("a", "alpha"), row("b", "beta")];
      return json({ items, nextCursor: "", total: items.length });
    });

    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "kubernetes.resource.list" },
        config: {
          columns,
          watch: { routeId: "kubernetes.resource.watch", synced: true },
        },
      },
    });
    await flushPromises();
    sockets[0].emit("open", {});
    await new Promise((r) => setTimeout(r, 150));
    expect(lists).toBe(1);
    expect(w.text()).not.toContain("beta");

    sockets[0].emit("message", { data: JSON.stringify({ type: "synced" }) });
    await vi.waitFor(() => expect(lists).toBe(2));
    await flushPromises();
    expect(w.text()).toContain("beta");
    w.unmount();
  });

  it("appends a live-added row instead of prepending it (no row-jump)", async () => {
    const sockets: FakeSocket[] = [];
    vi.stubGlobal(
      "WebSocket",
      class extends FakeSocket {
        constructor() {
          super();
          sockets.push(this);
        }
      },
    );
    installFetch((url) => {
      if (url.endsWith("/tickets")) return { body: { ticket: "t1" } };
      return {
        body: {
          items: [row("a", "alpha"), row("b", "beta")],
          nextCursor: "",
          total: 2,
        },
      };
    });

    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "kubernetes.resource.list" },
        config: { columns, watch: { routeId: "kubernetes.resource.watch" } },
      },
    });
    await flushPromises();
    expect(sockets).toHaveLength(1);

    sockets[0].emit("message", {
      data: JSON.stringify({
        type: "added",
        ref: { kind: "pod", name: "gamma", uid: "g" },
        resource: row("g", "gamma"),
      }),
    });
    await vi.waitFor(() => expect(w.findAll("tbody tr")).toHaveLength(3));
    const names = w.findAll("tbody tr").map((tr) => tr.text());
    expect(names).toHaveLength(3);
    expect(names[0]).toContain("alpha"); // existing rows keep their place
    expect(names.at(-1)).toContain("gamma"); // new row appended at the end
    w.unmount();
  });

  it("patches a visible row in place under a server view without refetching", async () => {
    const sockets: FakeSocket[] = [];
    const urls: string[] = [];
    vi.stubGlobal(
      "WebSocket",
      class extends FakeSocket {
        constructor() {
          super();
          sockets.push(this);
        }
      },
    );
    installFetch((url) => {
      urls.push(url);
      if (url.endsWith("/tickets")) return { body: { ticket: "t1" } };
      const u = new URL(url, "http://h");
      if (u.searchParams.get("filter") === "alpha") {
        return {
          body: { items: [row("a", "alpha")], nextCursor: "", total: 1 },
        };
      }
      return {
        body: {
          items: [row("a", "alpha"), row("b", "beta")],
          nextCursor: "",
          total: 2,
        },
      };
    });

    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "kubernetes.resource.list" },
        config: { columns, watch: { routeId: "kubernetes.resource.watch" } },
      },
    });
    await flushPromises();
    await w.find('input[type="search"]').setValue("alpha");
    await vi.waitFor(() =>
      expect(urls.some((u) => u.includes("filter=alpha"))).toBe(true),
    );
    await flushPromises();
    const before = urls.filter((u) => u.includes("filter=alpha")).length;

    // A modify of the visible row patches in place — no server round-trip.
    sockets[0].emit("message", {
      data: JSON.stringify({
        type: "modified",
        ref: { kind: "pod", name: "alpha", uid: "a" },
        resource: { ...row("a", "alpha"), state: "stopped" },
      }),
    });
    await vi.waitFor(() => expect(w.text()).toContain("stopped"));
    expect(urls.filter((u) => u.includes("filter=alpha")).length).toBe(before);
    w.unmount();
  });

  it("toggles selection when the selection-column cell is clicked (not just the checkbox)", async () => {
    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "docker.container.list" },
        config: { columns, selectable: true },
      },
    });
    await flushPromises();
    const cell = w.find("td[data-selection-cell]");
    expect(cell.exists()).toBe(true);
    await cell.trigger("click");
    // The cell padding toggles the row instead of navigating away.
    expect(w.emitted("select")).toBeFalsy();
    expect(w.findAll('tr[data-p-selected="true"]')).toHaveLength(1);
    w.unmount();
  });

  it("keeps editable tables selectable through the selection column only when row actions exist", async () => {
    const action: Action = {
      id: "db.row.inspect",
      label: "Inspect",
      routeId: "db.row.inspect",
      method: "POST",
      risk: RiskLevel.Safe,
      requiresConfirm: false,
    };
    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "postgresql.table.rows" },
        config: {
          columns: editableColumns,
          editable: true,
          rowActionIds: ["db.row.inspect"],
          update: { routeId: "postgresql.table.row.update", method: "PATCH" },
        },
        actions: [action],
      },
    });
    await flushPromises();

    await w.find("tbody td:nth-child(2)").trigger("click");
    expect(w.findAll('tr[data-p-selected="true"]')).toHaveLength(0);

    const cell = w.find("td[data-selection-cell]");
    expect(cell.exists()).toBe(true);
    await cell.trigger("click");
    expect(w.findAll('tr[data-p-selected="true"]')).toHaveLength(1);
    w.unmount();
  });

  it("navigates on row-click when rowClick is navigate", async () => {
    const w = mount(TablePanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "docker.container.list" },
        config: { columns, rowClick: "navigate" },
      },
    });
    await flushPromises();
    // Rows carry a ref → navigate; the detail dialog stays closed.
    await w.find("tbody tr").trigger("click");
    expect(w.emitted("select")).toBeTruthy();
    expect(document.body.textContent).not.toContain("Close");
    w.unmount();
  });
});
