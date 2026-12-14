import { ROW_KEY, ROW_REF, rowRef, type Row } from "@/types/projection";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { installFetch } from "@/test/fetchMock";
import { seedConnection } from "@/test/seedConnection";
import { RiskLevel, type Action, type Column } from "@/types/projection";
import { defineComponent } from "vue";
import TablePanel from "./TablePanel.vue";
import { provideEmbedded } from "../core/embedded";
import ColumnFilterPopover from "./filters/ColumnFilterPopover.vue";

const columns: Column[] = [
  { key: "name", label: "Name", sortable: true, filterable: true },
  { key: "state", label: "State", filterable: true },
  { key: "cpu", label: "CPU", type: "number" },
];

const items = [
  {
    [ROW_REF]: { kind: "c", name: "alpha", uid: "a" },
    name: "alpha",
    state: "up",
    cpu: 1,
  },
  {
    [ROW_REF]: { kind: "c", name: "beta", uid: "b" },
    name: "beta",
    state: "down",
    cpu: 22,
  },
];

let urls: string[] = [];
beforeEach(() => {
  setActivePinia(createPinia());
  seedConnection();
  urls = [];
  installFetch((url) => {
    urls.push(decodeURIComponent(url));
    return { body: { items, nextCursor: "", total: 2 } };
  });
});
afterEach(() => {
  vi.unstubAllGlobals();
});

const restart: Action = {
  id: "restart",
  label: "Restart",
  routeId: "c.restart",
  method: "POST",
  risk: RiskLevel.Write,
  requiresConfirm: false,
};

function mountGrid(config: Record<string, unknown> = {}) {
  return mount(TablePanel, {
    attachTo: document.body,
    props: {
      connectionId: "c1",
      source: { routeId: "c.list" },
      config: { columns, ...config },
      actions: [restart],
    },
  });
}

describe("TablePanel grid", () => {
  it("sends a column filter as where.<field> and clears it from its chip", async () => {
    const w = mountGrid();
    await flushPromises();
    w.findComponent(ColumnFilterPopover).vm.$emit("apply", {
      field: "state",
      op: "eq",
      value: "up",
    });
    await flushPromises();
    expect(urls.at(-1)).toContain("where.state=eq:up");
    expect(w.get('[data-test="active-filters"]').text()).toContain(
      "State = up",
    );
    await w.get('[data-test="remove-filter"]').trigger("click");
    await flushPromises();
    expect(urls.at(-1)).not.toContain("where.");
    expect(w.find('[data-test="active-filters"]').exists()).toBe(false);
    w.unmount();
  });

  it("right-aligns numeric columns", async () => {
    const w = mountGrid();
    await flushPromises();
    const cpu = w.findAll('td[data-col="cpu"] [data-test="table-cell-value"]');
    expect(cpu[0].classes()).toContain("justify-end");
    expect(cpu[0].classes()).toContain("tabular-nums");
    w.unmount();
  });

  it("keeps hidden columns across remounts of the same table", async () => {
    const first = mountGrid();
    await flushPromises();
    first
      .findComponent({ name: "MultiSelect" })
      .vm.$emit("update:modelValue", ["name", "cpu"]);
    await flushPromises();
    expect(
      first
        .findAll("thead th[data-col-head]")
        .map((t) => t.attributes("data-col-head")),
    ).toEqual(["name", "cpu"]);
    first.unmount();

    const second = mountGrid();
    await flushPromises();
    expect(
      second
        .findAll("thead th[data-col-head]")
        .map((t) => t.attributes("data-col-head")),
    ).toEqual(["name", "cpu"]);
    second.unmount();
  });

  it("moves cell focus with the arrow keys and copies the raw value", async () => {
    const w = mountGrid();
    await flushPromises();
    const start = w.get('tr[data-rid="k:a"] td[data-col="name"]');
    (start.element as HTMLElement).focus();
    await start.trigger("keydown", { key: "ArrowRight" });
    await start.trigger("keydown", { key: "ArrowDown" });
    const focused = document.activeElement as HTMLElement;
    expect(focused.dataset.col).toBe("state");
    expect(focused.closest("tr")?.dataset.rid).toBe("k:b");
    expect(focused.tabIndex).toBe(0);

    const setData = vi.fn();
    const copy = new Event("copy", { bubbles: true, cancelable: true });
    Object.defineProperty(copy, "clipboardData", { value: { setData } });
    focused.dispatchEvent(copy);
    expect(setData).toHaveBeenCalledWith("text/plain", "down");
    expect(copy.defaultPrevented).toBe(true);

    await w
      .get('tr[data-rid="k:b"] td[data-col="state"]')
      .trigger("keydown", { key: "ArrowLeft", shiftKey: true });
    const range = vi.fn();
    const copyRange = new Event("copy", { bubbles: true, cancelable: true });
    Object.defineProperty(copyRange, "clipboardData", {
      value: { setData: range },
    });
    (document.activeElement as HTMLElement).dispatchEvent(copyRange);
    expect(range).toHaveBeenCalledWith("text/plain", "beta\tdown");
    w.unmount();
  });

  it("exposes grid semantics with absolute row and column indexes", async () => {
    const w = mountGrid();
    await flushPromises();
    const table = w.get("table");
    expect(table.attributes("role")).toBe("grid");
    expect(table.attributes("aria-rowcount")).toBe("3");
    // name, state, cpu and the row menu.
    expect(table.attributes("aria-colcount")).toBe("4");
    expect(w.get("thead tr").attributes("aria-rowindex")).toBe("1");
    const beta = w.get('tr[data-rid="k:b"]');
    expect(beta.attributes("role")).toBe("row");
    expect(beta.attributes("aria-rowindex")).toBe("3");
    const cpu = beta.get('td[data-col="cpu"]');
    expect(cpu.attributes("role")).toBe("gridcell");
    expect(cpu.attributes("aria-colindex")).toBe("3");
    expect(w.get('th[data-col-head="state"]').attributes("aria-colindex")).toBe(
      "2",
    );
    w.unmount();
  });

  it("marks the copy range off aria-selected and announces it", async () => {
    const w = mountGrid();
    await flushPromises();
    const start = w.get('tr[data-rid="k:a"] td[data-col="name"]');
    (start.element as HTMLElement).focus();
    await flushPromises();
    expect(start.attributes("aria-selected")).toBeUndefined();

    await start.trigger("keydown", { key: "ArrowRight", shiftKey: true });
    await w
      .get('tr[data-rid="k:a"] td[data-col="state"]')
      .trigger("keydown", { key: "ArrowDown", shiftKey: true });
    await flushPromises();
    expect(w.findAll('td[data-in-range="true"]')).toHaveLength(4);
    expect(w.findAll("td[aria-selected]")).toHaveLength(0);
    expect(w.get('[data-test="grid-announcer"]').text()).toBe(
      "2 rows by 2 columns selected",
    );

    await w
      .get('tr[data-rid="k:b"] td[data-col="state"]')
      .trigger("keydown", { key: "Escape" });
    expect(w.findAll('td[data-in-range="true"]')).toHaveLength(0);
    w.unmount();
  });

  it("opens a context menu with copy, view and manifest row actions", async () => {
    const w = mountGrid({ menuActionIds: ["restart"] });
    await flushPromises();
    await w
      .get('tr[data-rid="k:a"] td[data-col="state"]')
      .trigger("contextmenu", { clientX: 10, clientY: 10 });
    await flushPromises();
    const menu = document.body.querySelector('[data-test="grid-context-menu"]');
    expect(menu?.textContent).toContain("View value");
    expect(menu?.textContent).toContain("Copy");
    expect(menu?.textContent).toContain("Filter: State = up");
    expect(menu?.textContent).toContain("Restart");
    w.unmount();
  });

  it("shows an inline action as a labeled button on every row and runs it for that row", async () => {
    const w = mountGrid({ inlineActionIds: ["restart"] });
    await flushPromises();
    const buttons = w.findAll('[data-test="row-inline-action"]');
    expect(buttons).toHaveLength(2);
    expect(buttons[1].text()).toBe("Restart");
    await buttons[1].trigger("click");
    await flushPromises();
    expect(urls.some((u) => u.includes("c.restart"))).toBe(true);
    w.unmount();
  });

  it("names each inline button by its row and shows only the clicked row busy", async () => {
    const w = mountGrid({ inlineActionIds: ["restart"] });
    await flushPromises();
    let buttons = w.findAll('[data-test="row-inline-action"]');
    expect(buttons.map((b) => b.attributes("aria-label"))).toEqual([
      "Restart alpha",
      "Restart beta",
    ]);
    const listed = globalThis.fetch;
    vi.stubGlobal("fetch", (input: RequestInfo | URL, init?: RequestInit) =>
      String(input).includes("c.restart")
        ? new Promise(() => {})
        : listed(input, init),
    );
    await buttons[1].trigger("click");
    await flushPromises();
    buttons = w.findAll('[data-test="row-inline-action"]');
    expect(buttons[1].attributes("disabled")).toBeDefined();
    expect(buttons[0].attributes("disabled")).toBeUndefined();
    w.unmount();
  });

  it("offers a ⋮ menu on every row", async () => {
    const w = mountGrid({ menuActionIds: ["restart"] });
    await flushPromises();
    const buttons = w.findAll('[data-test="row-menu-button"]');
    expect(buttons).toHaveLength(2);
    expect(buttons[1].attributes("aria-label")).toBe("Row actions");
    await buttons[1].trigger("click");
    await flushPromises();
    const menu = document.body.querySelector('[data-test="grid-row-menu"]');
    expect(menu?.textContent).toContain("Restart");
    w.unmount();
  });

  it("mounts a long page's row buttons a batch per frame after its rows", async () => {
    const many = Array.from({ length: 40 }, (_, i) => ({
      [ROW_REF]: { kind: "c", name: `n${i}`, uid: `u${i}` },
      name: `n${i}`,
      state: "up",
    }));
    installFetch(() => ({ body: { items: many, nextCursor: "", total: 40 } }));
    const w = mountGrid({ menuActionIds: ["restart"] });
    await flushPromises();
    // A screenful of rows first, bare; the rest and the buttons a frame later.
    expect(w.findAll("tbody tr[data-rid]")).toHaveLength(25);
    expect(w.findAll('[data-test="row-menu-button"]')).toHaveLength(0);
    const frame = async () => {
      await new Promise((r) => requestAnimationFrame(() => setTimeout(r, 1)));
      await flushPromises();
    };
    await frame();
    expect(w.findAll("tbody tr[data-rid]")).toHaveLength(40);
    const buttons = () => w.findAll('[data-test="row-menu-button"]').length;
    expect(buttons()).toBeGreaterThan(0);
    expect(buttons()).toBeLessThan(40);
    for (let i = 0; i < 5 && buttons() < 40; i++) await frame();
    expect(buttons()).toBe(40);
    w.unmount();
  });

  it("selects an editable cell on click and edits it on double-click", async () => {
    const w = mountGrid({
      columns: [
        { key: "name", label: "Name", readOnly: true },
        { key: "state", label: "State", editable: true, editor: "text" },
      ],
      editable: true,
      rowKey: ["name"],
      update: { routeId: "c.update", method: "POST" },
    });
    await flushPromises();
    const td = w.get('tr[data-rid="k:a"] td[data-col="state"]');
    await td.trigger("click");
    expect(td.attributes("data-editing")).toBeUndefined();
    expect(document.activeElement).toBe(td.element);
    await td.trigger("dblclick");
    await flushPromises();
    expect(td.attributes("data-editing")).toBe("true");
    w.unmount();
  });

  it("renders user fields named _id, label and ref in inferred columns", async () => {
    vi.unstubAllGlobals();
    installFetch(() => ({
      body: {
        items: [
          { _id: "d1", label: "L", ref: "r-1", n: 2 },
          { _id: "d2", label: "M", extra: true },
        ],
        nextCursor: "",
      },
    }));
    const w = mount(TablePanel, {
      props: { connectionId: "c1", source: { routeId: "m.docs" } },
    });
    await flushPromises();
    expect(
      w
        .findAll("thead th[data-col-head]")
        .map((t) => t.attributes("data-col-head")),
    ).toEqual(["_id", "label", "ref", "n", "extra"]);
    expect(
      w.get('td[data-col="n"] [data-test="table-cell-value"]').classes(),
    ).toContain("justify-end");
    w.unmount();
  });

  it("keeps user fields shaped like the envelope as data next to the row's own ref", async () => {
    vi.unstubAllGlobals();
    const userRef = { kind: "user", name: "not-a-link", uid: "u1" };
    installFetch(() => ({
      body: {
        items: [
          {
            ref: userRef,
            _key: "user key",
            _links: "user links",
            [ROW_REF]: { kind: "doc", name: "d1", uid: "d1" },
            [ROW_KEY]: { _id: "d1" },
          },
        ],
        nextCursor: "",
      },
    }));
    const w = mount(TablePanel, {
      props: { connectionId: "c1", source: { routeId: "m.docs" } },
    });
    await flushPromises();
    expect(
      w
        .findAll("thead th[data-col-head]")
        .map((t) => t.attributes("data-col-head")),
    ).toEqual(["ref", "_key", "_links"]);
    expect(w.get('td[data-col="_key"]').text()).toContain("user key");
    await w.get("tbody tr").trigger("click");
    expect(rowRef(w.emitted("select")?.[0]?.[0] as Row)?.uid).toBe("d1");
    w.unmount();
  });

  it("switches density for every grid", async () => {
    const w = mountGrid();
    await flushPromises();
    const grid = w.get('[data-test="data-grid"]');
    const before = grid.attributes("data-density");
    await w.get('[data-test="table-density"]').trigger("click");
    expect(grid.attributes("data-density")).not.toBe(before);
    w.unmount();
  });

  it("drops the chrome and pager of a compact table that fits one page, keeping sorting", async () => {
    const w = mountGrid({ compact: true });
    await flushPromises();
    expect(w.find('input[aria-label="Filter rows"]').exists()).toBe(false);
    expect(w.find('[data-test="column-chooser"]').exists()).toBe(false);
    expect(w.find('[data-pc-name="paginator"]').exists()).toBe(false);
    expect(w.findAll("tbody tr[data-rid]")).toHaveLength(2);
    await w.get('thead th[data-col-head="name"]').trigger("click");
    await flushPromises();
    expect(urls.at(-1)).toContain("sort=name");
  });

  it("is compact on its own inside a card, and keeps the pager when rows overflow", async () => {
    const host = defineComponent({
      components: { TablePanel },
      setup() {
        provideEmbedded();
        return { columns };
      },
      template: `<TablePanel connection-id="c1" :source="{ routeId: 'c.list' }" :config="{ columns }" />`,
    });
    const w = mount(host, { attachTo: document.body });
    await flushPromises();
    expect(w.find('input[aria-label="Filter rows"]').exists()).toBe(false);

    installFetch(() => ({ body: { items, nextCursor: "", total: 400 } }));
    const big = mount(host, { attachTo: document.body });
    await flushPromises();
    expect(big.find('[data-pc-name="paginator"]').exists()).toBe(true);
    expect(big.find('input[aria-label="Filter rows"]').exists()).toBe(true);
  });

  it("keeps header chrome out of the layout: arrow only when sorted, order only for multi-sort, no pin icon", async () => {
    const w = mountGrid({
      columns: columns.map((c) => ({ ...c, sortable: true })),
    });
    await flushPromises();
    const head = (key: string) => w.get(`thead th[data-col-head="${key}"]`);
    expect(head("name").find('[data-test="sort-indicator"]').exists()).toBe(
      false,
    );
    expect(head("name").find('[data-test="sort-hint"]').exists()).toBe(true);
    expect(head("name").text()).not.toMatch(/pin/i);

    await head("name").trigger("click");
    await flushPromises();
    expect(head("name").attributes("aria-sort")).toBe("ascending");
    expect(head("name").get('[data-test="sort-indicator"]').text()).toBe("");
    expect(head("name").find('[data-test="sort-hint"]').exists()).toBe(false);
    expect(head("state").find('[data-test="sort-indicator"]').exists()).toBe(
      false,
    );

    await head("state").trigger("click", { ctrlKey: true });
    await flushPromises();
    expect(head("name").get('[data-test="sort-indicator"]').text()).toBe("1");
    expect(head("state").get('[data-test="sort-indicator"]').text()).toBe("2");
  });

  it("advances the sort from the latest state when headers are clicked quickly", async () => {
    const w = mountGrid({
      columns: columns.map((c) => ({ ...c, sortable: true })),
    });
    await flushPromises();
    const head = w.findComponent({ name: "GridHead" });
    head.vm.$emit("sort", "name", false);
    head.vm.$emit("sort", "cpu", true);
    head.vm.$emit("sort", "cpu", true);
    await flushPromises();
    expect(
      w.get('thead th[data-col-head="name"]').attributes("aria-sort"),
    ).toBe("ascending");
    expect(w.get('thead th[data-col-head="cpu"]').attributes("aria-sort")).toBe(
      "descending",
    );
    expect(urls.at(-1)).toContain("sort=name");
    expect(urls.at(-1)).toContain("sort=-cpu");
  });

  it("exposes row selection on the row and announces it", async () => {
    const w = mountGrid({ selectable: true });
    await flushPromises();
    const a = w.get('tr[data-rid="k:a"]');
    const b = w.get('tr[data-rid="k:b"]');
    expect(a.attributes("aria-selected")).toBe("false");
    const cell = a.get('td[data-col="name"]');
    (cell.element as HTMLElement).focus();
    await cell.trigger("keydown", { key: " " });
    await flushPromises();
    expect(a.attributes("aria-selected")).toBe("true");
    expect(b.attributes("aria-selected")).toBe("false");
    const announcer = w.get('[data-test="grid-announcer"]');
    expect(announcer.text()).toBe("Row selected, 1 row selected");
    expect(w.get('[role="grid"]').attributes("aria-description")).toContain(
      "Space selects a row",
    );

    await cell.trigger("keydown", { key: " " });
    await flushPromises();
    expect(a.attributes("aria-selected")).toBe("false");
    expect(announcer.text()).toBe("Row deselected, 0 rows selected");
    w.unmount();
  });

  describe("header keyboard", () => {
    const head = (w: ReturnType<typeof mountGrid>, key: string) =>
      w.get(
        `thead th[data-col-index="${["name", "state", "cpu"].indexOf(key)}"]`,
      );
    const active = () => document.activeElement as HTMLElement;

    it("is one tab stop, so Tab goes on from the header to the rows", async () => {
      const w = mountGrid({ selectable: true });
      await flushPromises();
      const tabbable = [
        ...(w.element as HTMLElement).querySelectorAll<HTMLElement>("thead *"),
      ].filter((el) => el.tabIndex >= 0);
      expect(tabbable).toHaveLength(1);
      expect(tabbable[0]!.matches("th[data-head-cell]")).toBe(true);
      const controls = (w.element as HTMLElement).querySelectorAll<HTMLElement>(
        'thead button, thead [role="separator"], thead input',
      );
      expect(controls.length).toBeGreaterThan(0);
      for (const c of controls) expect(c.tabIndex).toBe(-1);
      const rowStops = [
        ...(w.element as HTMLElement).querySelectorAll<HTMLElement>("tbody *"),
      ].filter((el) => el.tabIndex >= 0);
      expect(rowStops).toHaveLength(1);
      expect(rowStops[0]!.matches("td[data-col]")).toBe(true);
      w.unmount();
    });

    it("moves between headers with the arrows, down into the column and back up", async () => {
      const w = mountGrid();
      await flushPromises();
      (head(w, "name").element as HTMLElement).focus();
      await head(w, "name").trigger("keydown", { key: "ArrowRight" });
      expect(active()).toBe(head(w, "state").element);
      expect(head(w, "state").attributes("tabindex")).toBe("0");
      expect(head(w, "name").attributes("tabindex")).toBe("-1");

      await head(w, "state").trigger("keydown", { key: "End" });
      expect(active()).toBe(head(w, "cpu").element);
      await head(w, "cpu").trigger("keydown", { key: "ArrowLeft" });
      await head(w, "state").trigger("keydown", { key: "ArrowDown" });
      await flushPromises();
      expect(active().dataset.col).toBe("state");
      expect(active().closest("tr")?.dataset.rid).toBe("k:a");

      await w
        .get('tr[data-rid="k:a"] td[data-col="state"]')
        .trigger("keydown", { key: "ArrowUp" });
      await flushPromises();
      expect(active()).toBe(head(w, "state").element);
      w.unmount();
    });

    it("returns focus to the header cell when its column menu closes", async () => {
      const w = mountGrid();
      await flushPromises();
      const name = head(w, "name");
      (name.element as HTMLElement).focus();
      await name.trigger("keydown", { key: "F10", shiftKey: true });
      await flushPromises();
      // The closing menu hands focus back to the button that opened it.
      (
        name.get('[aria-label="Column options for Name"]')
          .element as HTMLElement
      ).focus();
      expect(active()).toBe(name.element);

      await name.trigger("keydown", { key: "F2" });
      (
        name.get('[aria-label="Column options for Name"]')
          .element as HTMLElement
      ).focus();
      expect(active().getAttribute("aria-label")).toBe(
        "Column options for Name",
      );
      w.unmount();
    });

    it("hands F2 to a header's controls until Escape, and sorts on Enter", async () => {
      const w = mountGrid();
      await flushPromises();
      const name = head(w, "name");
      (name.element as HTMLElement).focus();
      await name.trigger("keydown", { key: "F2" });
      expect(active().getAttribute("aria-label")).toBe("Filter Name");
      await name.find('[aria-label="Filter Name"]').trigger("keydown", {
        key: "ArrowRight",
      });
      expect(active().getAttribute("aria-label")).toBe(
        "Column options for Name",
      );
      await name
        .find('[aria-label="Column options for Name"]')
        .trigger("keydown", { key: "Escape" });
      expect(active()).toBe(name.element);

      await name.trigger("keydown", { key: "Enter" });
      await flushPromises();
      expect(head(w, "name").attributes("aria-sort")).toBe("ascending");
      w.unmount();
    });
  });

  it("marks what the search and a column filter match in the cells", async () => {
    const w = mountGrid();
    await flushPromises();
    expect(w.findAll("mark[data-cell-match]")).toHaveLength(0);
    await w.get('input[aria-label="Filter rows"]').setValue("ET");
    const marked = w.findAll("mark[data-cell-match]");
    expect(marked.map((m) => m.text())).toEqual(["et"]);
    expect(marked[0]!.element.closest("td")!.dataset.col).toBe("name");
    expect(w.get('tr[data-rid="k:b"] td[data-col="name"]').text()).toBe("beta");
    w.unmount();
  });
});
