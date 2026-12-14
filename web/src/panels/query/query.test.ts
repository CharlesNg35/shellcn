import { describe, expect, it, vi } from "vitest";
import { computed, nextTick } from "vue";
import { buildRunRequest, frameMarks, ranText } from "./runRequest";
import { createCodeMirrorEditor, setEditorMarks } from "@/codemirror";
import { hottest, planRows } from "./planRows";
import { appendPage, dropCursor, resultSummary } from "./queryResults";
import { canFormat, formatQuery } from "./formatQuery";
import { useQueryContext } from "./useQueryContext";
import { fitsHistory, MAX_HISTORY_QUERY_BYTES } from "./useQueryHistory";
import type { StreamControl } from "@/types/projection";

const fetchPage = vi.hoisted(() => vi.fn());
vi.mock("@/api/dataSource", async (orig) => ({
  ...(await orig<typeof import("@/api/dataSource")>()),
  fetchPage,
}));

describe("buildRunRequest", () => {
  const text = "SELECT 1;\nSELECT 2;";
  it("sends the cursor when the stream runs statements at the cursor", () => {
    expect(buildRunRequest(text, { from: 12, to: 12 }, "run", true)).toEqual({
      query: text,
      cursor: 12,
      base: 0,
    });
  });
  it("sends only the selection, offset by its start", () => {
    expect(buildRunRequest(text, { from: 10, to: 18 }, "run", true)).toEqual({
      query: "SELECT 2",
      base: 10,
    });
  });
  it("runs everything on Run all and without cursor support", () => {
    expect(buildRunRequest(text, { from: 3, to: 3 }, "all", true)).toEqual({
      query: text,
      base: 0,
    });
    expect(buildRunRequest(text, { from: 3, to: 3 }, "run", false)).toEqual({
      query: text,
      base: 0,
    });
  });
  it("asks for a plan on explain", () => {
    expect(
      buildRunRequest(text, { from: 0, to: 0 }, "analyze", true).explain,
    ).toBe("analyze");
  });
});

describe("frameMarks and ranText", () => {
  it("shifts ranges by the selection offset", () => {
    const marks = frameMarks(
      {
        statements: [{ columns: [], rows: [], range: { from: 0, to: 8 } }],
        statementRange: { from: 10, to: 20 },
      },
      5,
    );
    expect(marks).toEqual([
      { from: 5, to: 13, kind: "executed", line: true },
      { from: 5, to: 13, kind: "executed" },
      { from: 15, to: 15, kind: "error", line: true },
    ]);
  });
  it("records only the statement a cursor run executed", () => {
    const text = "SELECT 1;\nSELECT 2;";
    const req = { query: text, cursor: 12, base: 0 };
    const frame = {
      statements: [{ columns: [], rows: [], range: { from: 10, to: 18 } }],
    };
    expect(ranText(text, frame, req)).toBe("SELECT 2");
  });
});

describe("executed marks in the editor", () => {
  it("rails every line of a multi-line executed statement", () => {
    const parent = document.body.appendChild(document.createElement("div"));
    const editor = createCodeMirrorEditor(parent, {
      value: "SELECT 1;\nSELECT\n  2;\nSELECT 3;",
    });
    setEditorMarks(
      editor,
      frameMarks(
        {
          statements: [{ columns: [], rows: [], range: { from: 10, to: 20 } }],
        },
        0,
      ),
    );
    const railed = [
      ...parent.querySelectorAll(".cm-line.cm-shellcn-executed-line"),
    ].map((l) => l.textContent);
    expect(railed).toEqual(["SELECT", "  2;"]);
    expect(parent.querySelector(".cm-shellcn-executed-mark")).not.toBeNull();
    editor.view.destroy();
    parent.remove();
  });
});

describe("resultSummary", () => {
  it("reads DML tags as affected rows and result sets as row counts", () => {
    expect(
      resultSummary({ columns: [], rows: [], commandTag: "UPDATE 3" }),
    ).toBe("3 rows updated");
    expect(
      resultSummary({ columns: [], rows: [], commandTag: "INSERT 0 1" }),
    ).toBe("1 row inserted");
    expect(
      resultSummary({ columns: [], rows: [], commandTag: "CREATE TABLE" }),
    ).toBe("CREATE TABLE");
    expect(
      resultSummary({
        columns: ["a"],
        rows: [[1], [2]],
        commandTag: "SELECT 2",
      }),
    ).toBe("2 rows");
    expect(
      resultSummary({
        columns: ["n", "nModified"],
        rows: [[1, 1]],
        commandTag: "update 1 matched, 1 modified",
      }),
    ).toBe("update 1 matched, 1 modified");
  });
});

describe("planRows", () => {
  const plan = {
    columns: [{ key: "time", label: "Time", numeric: true }],
    nodes: [
      {
        title: "Join",
        values: { time: 5 },
        children: [
          { title: "Scan a", values: { time: 4 } },
          { title: "Scan b", values: { time: 1 } },
        ],
      },
    ],
  };
  it("flattens depth-first and hides collapsed subtrees", () => {
    expect(
      planRows(plan, new Set()).map((r) => [r.node.title, r.depth]),
    ).toEqual([
      ["Join", 0],
      ["Scan a", 1],
      ["Scan b", 1],
    ]);
    expect(planRows(plan, new Set(["0"]))).toHaveLength(1);
    expect(hottest(plan)).toEqual({ time: 5 });
  });
});

describe("formatQuery", () => {
  it("formats SQL in the editor's dialect and pretty-prints JSON", async () => {
    expect(canFormat("postgresql")).toBe(true);
    expect(canFormat("mongosh")).toBe(false);
    const out = await formatQuery("select a,b from t where a=1", "postgresql");
    expect(out).toContain("\nfrom");
    expect(out.split("\n").length).toBeGreaterThan(3);
    expect(await formatQuery('{"a":1}', "json")).toBe('{\n  "a": 1\n}');
  });
});

describe("useQueryContext", () => {
  const controls: StreamControl[] = [
    {
      param: "database",
      label: "Database",
      optionsSource: { routeId: "x.databases" },
    },
    {
      param: "schema",
      label: "Schema",
      optionsSource: {
        routeId: "x.schemas",
        params: { database: "${control.database}" },
      },
    },
  ];
  it("starts on the panel's database and reloads schemas when it changes", async () => {
    fetchPage.mockImplementation(
      async (
        _c: string,
        source: { routeId: string },
        ctx: { controls?: Record<string, string> },
      ) => {
        if (source.routeId === "x.databases") {
          return {
            items: [
              { label: "app", value: "app" },
              { label: "shop", value: "shop" },
            ],
          };
        }
        const db = ctx.controls?.database;
        return { items: [{ label: `${db}_s`, value: `${db}_s` }] };
      },
    );
    const ctx = useQueryContext(
      "c1",
      computed(() => controls),
      { routeId: "x.query", params: { database: "${resource.uid}" } },
      { resource: { kind: "database", name: "shop", uid: "shop" } },
    );
    await ctx.load();
    expect(ctx.values.database).toBe("shop");
    expect(ctx.values.schema).toBe("shop_s");
    await ctx.select("database", "app");
    await nextTick();
    expect(ctx.params.value).toEqual({ database: "app", schema: "app_s" });
  });
});

describe("fitsHistory", () => {
  it("counts bytes, not characters, against the server's cap", () => {
    expect(fitsHistory("x".repeat(MAX_HISTORY_QUERY_BYTES))).toBe(true);
    expect(fitsHistory("x".repeat(MAX_HISTORY_QUERY_BYTES + 1))).toBe(false);
    expect(fitsHistory("é".repeat(MAX_HISTORY_QUERY_BYTES / 2 + 1))).toBe(
      false,
    );
  });
});

describe("cursor pages", () => {
  const base = {
    columns: ["n"],
    rows: [[1], [2]],
    truncated: true,
    rowLimit: 2,
    cursor: "c1",
  };
  it("appends a page to the result it was read from and follows its cursor", () => {
    const other = { columns: ["x"], rows: [[9]] };
    const [merged, untouched] = appendPage([base, other], "c1", {
      columns: ["n"],
      rows: [[3], [4]],
      truncated: true,
      cursor: "c1",
    });
    expect(merged.rows).toEqual([[1], [2], [3], [4]]);
    expect(merged.cursor).toBe("c1");
    expect(resultSummary(merged)).toBe("first 4 rows");
    expect(untouched).toBe(other);
    const [done] = appendPage([merged], "c1", { columns: ["n"], rows: [[5]] });
    expect(done.cursor).toBeUndefined();
    expect(done.truncated).toBeFalsy();
    expect(resultSummary(done)).toBe("5 rows");
  });
  it("forgets a cursor that is gone", () => {
    expect(dropCursor([base], "c1")[0].cursor).toBeUndefined();
  });
});
