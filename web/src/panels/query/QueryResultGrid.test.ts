import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import QueryResultGrid from "./QueryResultGrid.vue";
import type { StatementResult } from "./queryResults";

function result(rows: unknown[][]): StatementResult {
  return {
    statement: "select",
    columns: ["id", "name"],
    columnTypes: ["int8", "text"],
    rows,
  } as StatementResult;
}

function column(w: ReturnType<typeof mount>, j: number): string[] {
  return w
    .findAll("tbody tr")
    .filter((tr) => tr.findAll("td").length > 1)
    .map((tr) => tr.findAll("td")[j]!.text());
}

describe("QueryResultGrid", () => {
  it("sorts a bigint column numerically and cycles back to the result order", async () => {
    const w = mount(QueryResultGrid, {
      props: {
        result: result([
          ["9007199254740993", "c"],
          ["10", "a"],
          ["9", null],
          ["9007199254740992", "b"],
        ]),
      },
    });
    const head = w.findAll("thead th")[0]!;
    await head.trigger("click");
    expect(head.attributes("aria-sort")).toBe("ascending");
    expect(head.find('[data-test="query-sort-indicator"]').exists()).toBe(true);
    expect(column(w, 0)).toEqual([
      "9",
      "10",
      "9007199254740992",
      "9007199254740993",
    ]);
    await head.trigger("keydown", { key: "Enter" });
    expect(head.attributes("aria-sort")).toBe("descending");
    expect(column(w, 0)[0]).toBe("9007199254740993");
    await head.trigger("click");
    expect(head.attributes("aria-sort")).toBe("none");
    expect(column(w, 0)[0]).toBe("9007199254740993");
    expect(column(w, 0)[1]).toBe("10");
    expect(w.findAll('[data-test="query-cell-null"]')).toHaveLength(1);
  });

  it("keeps the header one tab stop and resizes a column from F2", async () => {
    const w = mount(QueryResultGrid, {
      props: { result: result([["1", "a"]]) },
      attachTo: document.body,
    });
    const [id, name] = w.findAll("thead th[data-head-cell]");
    expect(id!.attributes("tabindex")).toBe("0");
    expect(name!.attributes("tabindex")).toBe("-1");
    expect(
      w.findAll('[role="separator"]').map((h) => h.attributes("tabindex")),
    ).toEqual(["-1", "-1"]);

    (id!.element as HTMLElement).focus();
    await id!.trigger("keydown", { key: "ArrowRight" });
    expect(document.activeElement).toBe(name!.element);
    await name!.trigger("keydown", { key: "F2" });
    const handle = name!.get('[role="separator"]');
    expect(document.activeElement).toBe(handle.element);
    const before = Number(handle.attributes("aria-valuenow"));
    await handle.trigger("keydown", { key: "ArrowRight" });
    expect(Number(handle.attributes("aria-valuenow"))).toBe(before + 16);
    expect(document.activeElement).toBe(handle.element);
    await handle.trigger("keydown", { key: "Escape" });
    expect(document.activeElement).toBe(name!.element);
    w.unmount();
  });

  it("renders only a window of rows for a large result", () => {
    const rows = Array.from({ length: 500 }, (_, i) => [String(i), `n${i}`]);
    const w = mount(QueryResultGrid, { props: { result: result(rows) } });
    expect(w.find("table").attributes("aria-rowcount")).toBe("501");
    expect(w.findAll("tbody td").length).toBeLessThan(500);
  });

  it("says when a result has no rows", () => {
    const w = mount(QueryResultGrid, { props: { result: result([]) } });
    expect(w.text()).toContain("No rows.");
  });

  it("offers the rows left in a cursor and asks for them by name", async () => {
    const w = mount(QueryResultGrid, {
      props: {
        result: {
          ...result([["1", "a"]]),
          truncated: true,
          rowLimit: 1,
          cursor: "c1",
        },
      },
    });
    expect(w.find('[data-test="query-result-limited"]').exists()).toBe(false);
    const more = w.get('[data-test="query-result-load-more"]');
    expect(more.text()).toBe("Load 1 more");
    await more.trigger("click");
    expect(w.emitted("fetch-more")).toEqual([["c1"]]);
    await w.setProps({ fetching: true });
    expect(more.attributes("disabled")).toBeDefined();
  });

  it("explains a limit it cannot page past", () => {
    const w = mount(QueryResultGrid, {
      props: {
        result: { ...result([["1", "a"]]), truncated: true, rowLimit: 1 },
      },
    });
    expect(w.find('[data-test="query-result-load-more"]').exists()).toBe(false);
    expect(w.get('[data-test="query-result-limited"]').text()).toContain(
      "first 1 rows",
    );
  });
});
