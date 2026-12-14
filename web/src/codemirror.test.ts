import { describe, expect, it, vi } from "vitest";
import {
  CompletionContext,
  type CompletionResult,
} from "@codemirror/autocomplete";
import { EditorState } from "@codemirror/state";
import {
  darkPalette,
  darkTokens,
  foldMarker,
  lightPalette,
  lightTokens,
  markLayers,
  themeVariablesCss,
} from "./codemirror";
import {
  buildSqlSchema,
  onDemandColumnSource,
  ON_DEMAND_RETRY_MS,
  signatureIndex,
  statementTables,
} from "./codemirrorCompletion";
import type { CompletionCatalog } from "./types/completion";
import { callAt } from "./codemirrorSignature";
import { contrast, paint, parse } from "./test/contrast";

describe("buildSqlSchema", () => {
  it("nests typed columns under their table and namespace", () => {
    const schema = buildSqlSchema({
      defaultNamespace: "public",
      items: [
        { label: "public", type: "namespace", detail: "schema" },
        { label: "users", type: "table", detail: "table", parent: "public" },
        {
          label: "id",
          type: "column",
          detail: "bigint",
          parent: "public.users",
        },
        {
          label: "email",
          type: "column",
          detail: "text",
          parent: "public.users",
        },
        { label: "SELECT", type: "keyword" },
      ],
    }) as unknown as Record<
      string,
      {
        children: Record<
          string,
          { children: { label: string; detail?: string }[] }
        >;
      }
    >;
    const columns = schema.public.children.users.children;
    expect(columns.map((c) => [c.label, c.detail])).toEqual([
      ["id", "bigint"],
      ["email", "text"],
    ]);
  });

  it("keeps columns whose table entry came later", () => {
    const schema = buildSqlSchema({
      items: [
        { label: "id", type: "column", parent: "s.t" },
        { label: "t", type: "view", parent: "s" },
      ],
    }) as unknown as Record<
      string,
      { children: Record<string, { children: unknown[] }> }
    >;
    expect(schema.s.children.t.children).toHaveLength(1);
  });

  it("ignores non-relational catalog entries", () => {
    expect(
      Object.keys(
        buildSqlSchema({ items: [{ label: "SELECT", type: "keyword" }] }),
      ),
    ).toHaveLength(0);
  });
});

describe("signature help", () => {
  it("finds the innermost open call and the argument under the cursor", () => {
    expect(callAt("SELECT round(price, ")).toMatchObject({
      name: "round",
      argument: 1,
    });
    expect(callAt("SELECT coalesce(a, lower(b")).toMatchObject({
      name: "lower",
      argument: 0,
    });
    expect(callAt("SELECT lower(b), ")).toBeNull();
  });

  it("ignores parentheses and commas inside strings and comments", () => {
    expect(callAt("SELECT concat('a,(b', -- x(, y\n c")).toMatchObject({
      name: "concat",
      argument: 1,
    });
  });

  it("resets at a statement boundary", () => {
    expect(callAt("SELECT f(1;\nSELECT ")).toBeNull();
  });

  it("reports the absolute position of the parenthesis", () => {
    expect(callAt("x f(", 10)?.open).toBe(13);
  });

  it("indexes overloads by bare, case-folded name", () => {
    const index = signatureIndex(
      {
        items: [
          { label: "ROUND", type: "function", signatures: [{ params: ["x"] }] },
          { label: "db.stats", type: "function", signatures: [{ params: [] }] },
        ],
      },
      false,
    );
    expect(index.get("round")?.signatures).toHaveLength(1);
    expect(index.get("stats")?.name).toBe("stats");
  });
});

describe("editor colors", () => {
  const schemes = [
    { name: "light", palette: lightPalette, tokens: lightTokens },
    { name: "dark", palette: darkPalette, tokens: darkTokens },
  ];

  it.each(schemes)(
    "keeps every $name token at 4.5:1 on every layer painted under text",
    ({ palette: p, tokens }) => {
      const underlays = [
        [],
        [p.activeLine],
        [p.selection],
        [p.selectionFocused],
        [p.activeLine, p.selectionFocused],
        [p.matchingBracket],
        [p.activeLine, p.matchingBracket],
        ...(["error", "executed"] as const).flatMap((kind) => {
          const line = markLayers[`${kind}Line`];
          const mark = markLayers[`${kind}Mark`];
          return [
            [line],
            [mark],
            [line, mark],
            [p.selectionFocused, line, mark],
            [p.activeLine, p.selectionFocused, mark],
            [p.activeLine, p.selectionFocused, line, mark],
          ];
        }),
      ];
      const failures: string[] = [];
      for (const under of underlays) {
        for (const mark of [[], [p.searchMatch], [p.searchMatchSelected]]) {
          const bg = paint(p.background, [...under, ...mark]);
          for (const [token, color] of Object.entries({
            ...tokens,
            foreground: p.foreground,
          })) {
            const ratio = contrast(parse(color).rgb, bg);
            if (ratio < 4.5) {
              failures.push(
                `${token} ${ratio.toFixed(2)} on ${[...under, ...mark].join(" + ") || "base"}`,
              );
            }
          }
        }
      }
      expect(failures).toEqual([]);
    },
  );

  it.each(schemes)(
    "marks the $name executed line with a rail at 3:1 on every layer",
    ({ palette: p }) => {
      const line = markLayers.executedLine;
      for (const under of [
        [line],
        [p.activeLine, line],
        [p.selectionFocused, line],
        [p.activeLine, p.selectionFocused, line],
      ]) {
        expect(
          contrast(parse(p.executedRail).rgb, paint(p.background, under)),
        ).toBeGreaterThanOrEqual(3);
      }
    },
  );

  it.each(schemes)("keeps $name gutter numbers readable", ({ palette: p }) => {
    expect(
      contrast(parse(p.gutterForeground).rgb, paint(p.background, [])),
    ).toBeGreaterThanOrEqual(4.5);
    expect(
      contrast(
        parse(p.activeLineGutterForeground).rgb,
        paint(p.background, [p.activeLineGutterBackground]),
      ),
    ).toBeGreaterThanOrEqual(4.5);
  });
});

describe("statementTables", () => {
  it("finds the tables a statement reads or writes", () => {
    expect(statementTables("SELECT ema FROM customers")).toEqual(["customers"]);
    expect(
      statementTables(
        'SELECT * FROM shop.orders o JOIN "Line Items" li ON li.id = o.id',
      ),
    ).toEqual(["shop.orders", "Line Items"]);
    expect(statementTables("SELECT 1 FROM a x, b AS y, c WHERE 1")).toEqual([
      "a",
      "b",
      "c",
    ]);
    expect(statementTables("UPDATE accounts SET ")).toEqual(["accounts"]);
    expect(statementTables("INSERT INTO `logs` (")).toEqual(["logs"]);
  });
});

describe("onDemandColumnSource", () => {
  const catalog: CompletionCatalog = {
    defaultNamespace: "shop",
    columnsOnDemand: true,
    items: [
      { label: "shop", type: "namespace" },
      { label: "orders", type: "table", parent: "shop" },
      { label: "events", type: "table", parent: "audit" },
      { label: "kept", type: "table", parent: "shop" },
      { label: "id", type: "column", parent: "shop.kept" },
    ],
  };
  const columnsOf = (relation: string): CompletionCatalog => ({
    items: [
      { label: "id", type: "column", parent: relation, detail: "bigint" },
      { label: "total", type: "column", parent: relation, detail: "numeric" },
    ],
  });

  async function complete(
    source: NonNullable<ReturnType<typeof onDemandColumnSource>>,
    doc: string,
  ): Promise<CompletionResult | null> {
    const pos = doc.indexOf("|");
    const state = EditorState.create({ doc: doc.replace("|", "") });
    return source(new CompletionContext(state, pos, false));
  }

  it("asks for a left-out table's columns once, after its name and a dot", async () => {
    const load = vi.fn(async (r: string) => columnsOf(r));
    const source = onDemandColumnSource(catalog, load)!;

    const first = await complete(source, "SELECT orders.to| FROM orders");
    expect(first?.options.map((o) => o.label)).toEqual(["id", "total"]);
    expect(first?.from).toBe("SELECT orders.".length);
    await complete(source, "SELECT orders.| FROM orders");
    expect(load).toHaveBeenCalledTimes(1);
    expect(load).toHaveBeenCalledWith("shop.orders");
  });

  it("resolves an alias and a qualified name", async () => {
    const load = vi.fn(async (r: string) => columnsOf(r));
    const source = onDemandColumnSource(catalog, load)!;

    const aliased = await complete(source, "SELECT e.| FROM audit.events e");
    expect(aliased?.options).toHaveLength(2);
    expect(load).toHaveBeenLastCalledWith("audit.events");
    await complete(source, "SELECT * FROM shop.orders WHERE shop.orders.|");
    expect(load).toHaveBeenLastCalledWith("shop.orders");
  });

  it("offers a bare word the columns of the tables its statement reads", async () => {
    const source = onDemandColumnSource(catalog, async (r) => columnsOf(r))!;

    const result = await complete(source, "SELECT to| FROM orders");
    expect(result?.options.map((o) => [o.label, o.boost])).toEqual([
      ["id", 4],
      ["total", 4],
    ]);
  });

  it("leaves tables the catalog carries whole to the catalog", async () => {
    const load = vi.fn(async (r: string) => columnsOf(r));
    const source = onDemandColumnSource(catalog, load)!;

    expect(await complete(source, "SELECT kept.| FROM kept")).toBeNull();
    expect(await complete(source, "SELECT shop.|")).toBeNull();
    expect(load).not.toHaveBeenCalled();
  });

  it("waits before asking again for a table that failed", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    try {
      const load = vi
        .fn<(r: string) => Promise<CompletionCatalog>>()
        .mockRejectedValueOnce(new Error("denied"))
        .mockImplementation(async (r) => columnsOf(r));
      const source = onDemandColumnSource(catalog, load)!;

      for (const doc of ["orders.|", "orders.i|", "orders.id|", "orders.t|"]) {
        expect(await complete(source, `SELECT ${doc} FROM orders`)).toBeNull();
      }
      expect(load).toHaveBeenCalledTimes(1);

      vi.advanceTimersByTime(ON_DEMAND_RETRY_MS);
      const retried = await complete(source, "SELECT orders.| FROM orders");
      expect(retried?.options).toHaveLength(2);
      expect(load).toHaveBeenCalledTimes(2);
    } finally {
      vi.useRealTimers();
    }
  });

  it("matches a name typed in another case, preferring the folded one", async () => {
    const mixed: CompletionCatalog = {
      defaultNamespace: "public",
      columnsOnDemand: true,
      items: [
        { label: "orders", type: "table", parent: "public" },
        { label: "users", type: "table", parent: "public" },
        { label: "Users", type: "table", parent: "public" },
        { label: "Audit", type: "table", parent: "Logs" },
      ],
    };
    const load = vi.fn(async (r: string) => columnsOf(r));
    const source = onDemandColumnSource(mixed, load)!;

    expect(
      (await complete(source, "SELECT ORDERS.| FROM ORDERS"))?.options,
    ).toHaveLength(2);
    expect(load).toHaveBeenLastCalledWith("public.orders");
    await complete(source, "SELECT USERS.| FROM USERS");
    expect(load).toHaveBeenLastCalledWith("public.users");
    await complete(source, 'SELECT "Users".| FROM "Users"');
    expect(load).toHaveBeenLastCalledWith("public.Users");
    await complete(source, "SELECT logs.audit.| FROM logs.audit");
    expect(load).toHaveBeenLastCalledWith("Logs.Audit");
  });
});

describe("editor theme variables", () => {
  it("sets every color for both themes on the root, the dark set under .dark", () => {
    const [light, dark] = themeVariablesCss().split("\n");
    expect(light).toMatch(/^:root \{/);
    expect(dark).toMatch(/^:root\.dark \{/);
    expect(light).toContain(`--cm-background: ${lightPalette.background};`);
    expect(dark).toContain(`--cm-background: ${darkPalette.background};`);
    expect(dark).toContain(`--cm-tok-keyword: ${darkTokens.keyword};`);
    expect(light).toContain(
      `--cm-active-line-gutter-background: ${lightPalette.activeLineGutterBackground};`,
    );
    const count = (css: string) => css.match(/--cm-/g)?.length;
    expect(count(light)).toBe(
      Object.keys(lightPalette).length + Object.keys(lightTokens).length,
    );
    expect(count(dark)).toBe(count(light));
  });

  it("installs them once in the document", () => {
    expect(
      document.querySelectorAll("style#shellcn-codemirror-theme"),
    ).toHaveLength(1);
  });
});

describe("fold markers", () => {
  it.each([
    [true, "Fold line"],
    [false, "Unfold line"],
  ])("draw an SVG chevron with a label (open %s)", (open, label) => {
    const el = foldMarker(open);
    expect(el.getAttribute("aria-label")).toBe(label);
    expect(el.getAttribute("role")).toBe("img");
    expect(el.querySelector("svg path")).not.toBeNull();
    expect(el.textContent).toBe("");
  });
});
