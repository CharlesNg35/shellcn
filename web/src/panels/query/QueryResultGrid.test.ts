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
});
