import { describe, expect, it } from "vitest";
import { nextTick, ref } from "vue";
import {
  ColumnPriority,
  ColumnType,
  type Column as ColumnSpec,
  type Row,
} from "@/types/projection";
import {
  autoColumnWidth,
  FLEX_FLOOR_PX,
  FLEX_MIN_PX,
  fitColumns,
  MAX_AUTO_COLUMN_PX,
  middleEllipsis,
  textWidth,
} from "./columnSizing";
import { useColumnLayout, type ColumnLayoutState } from "./useColumnLayout";

const text = (row: Row, col: ColumnSpec) => String(row[col.key] ?? "");

const processlist: ColumnSpec[] = [
  { key: "id", label: "ID", type: ColumnType.Number },
  { key: "command", label: "Command", type: ColumnType.Badge },
  { key: "time", label: "Time", type: ColumnType.Number },
  { key: "query", label: "Query" },
  { key: "state", label: "State" },
];
const rows: Row[] = [
  {
    id: 5,
    command: "Daemon",
    time: 146,
    query: "",
    state: "Waiting on empty queue",
  },
  {
    id: 77,
    command: "Query",
    time: 0,
    query:
      "SELECT p.ID AS id, p.USER AS `user`, p.HOST AS host, p.DB AS db, p.COMMAND AS command, p.TIME AS time FROM information_schema.PROCESSLIST p",
    state: "executing",
  },
];

describe("autoColumnWidth", () => {
  it("keeps short numbers and badges at their natural width", () => {
    const id = autoColumnWidth(processlist[0], rows, text);
    const command = autoColumnWidth(processlist[1], rows, text);
    expect(id.flex).toBe(false);
    expect(command.flex).toBe(false);
    expect(id.px).toBeLessThan(120);
    expect(command.px).toBeLessThan(170);
  });

  it("marks long text as flexible and caps it", () => {
    const query = autoColumnWidth(processlist[3], rows, text);
    expect(query.flex).toBe(true);
    expect(query.px).toBeLessThanOrEqual(MAX_AUTO_COLUMN_PX);
  });
});

describe("fitColumns", () => {
  const natural = processlist.map((c) => ({
    key: c.key,
    ...autoColumnWidth(c, rows, text),
    locked: false,
  }));
  const sum = (w: Record<string, number>) =>
    Object.values(w).reduce((a, b) => a + b, 0);

  it("shrinks long text so trailing short columns stay on screen", () => {
    const room =
      sum(Object.fromEntries(natural.map((c) => [c.key, c.px]))) - 120;
    const fit = fitColumns(natural, room);
    expect(sum(fit)).toBeLessThanOrEqual(room);
    const state = natural.find((c) => c.key === "state")!;
    expect(fit.state).toBe(state.px);
    expect(fit.query).toBeGreaterThanOrEqual(FLEX_MIN_PX);
  });

  it("gives spare width to long text, not to every column", () => {
    const fit = fitColumns(natural, 2000);
    expect(sum(fit)).toBeGreaterThanOrEqual(1999);
    expect(fit.id).toBe(natural[0].px);
    expect(fit.query).toBeGreaterThan(natural[3].px);
  });

  it("never leaves a column cut by the view's edge", () => {
    const col = (key: string, px: number, min = 56, flex = false) => ({
      key,
      px,
      min,
      max: Infinity,
      flex,
      priority: "normal" as const,
      locked: false,
    });
    const edgeOf = (fit: Record<string, number>, room: number) => {
      let x = 0;
      for (const w of Object.values(fit)) {
        if (x < room && x + w > room) return x;
        x += w;
      }
      return null;
    };
    // Long text stays readable narrowed to the edge.
    const narrow = fitColumns(
      [col("a", 200), col("b", 200), col("c", 400, 60, true), col("d", 200)],
      600,
    );
    expect(narrow.c).toBe(200);
    expect(edgeOf(narrow, 600)).toBeNull();
    // A short-value column is never clipped: it moves past the edge and
    // the others widen.
    const pushed = fitColumns(
      [col("a", 200), col("b", 200), col("c", 200, 60), col("d", 200)],
      430,
    );
    expect(pushed.a + pushed.b).toBe(430);
    expect(pushed.c).toBe(200);
    expect(edgeOf(pushed, 430)).toBeNull();
    // Columns after the data that scroll away move the edge with them.
    const trailing = fitColumns(
      [col("a", 200), col("b", 200), col("c", 200, 60), col("d", 200)],
      386,
      44,
    );
    expect(trailing.a + trailing.b).toBe(430);
  });

  it("narrows long names toward FLEX_FLOOR_PX to bring whole columns into view", () => {
    const col = (key: string, px: number, flex = false) => ({
      key,
      px,
      min: 56,
      max: Infinity,
      flex,
      priority: "normal" as const,
      locked: false,
    });
    const pods = [
      col("name", 300, true),
      col("ready", 80),
      col("status", 110),
      col("restarts", 90),
      col("cpu", 90),
      col("memory", 100),
      col("age", 100),
    ];
    const fit = fitColumns(pods, 620);
    const inView = (w: Record<string, number>) => {
      let x = 0;
      return pods.filter((c) => (x += w[c.key]) <= 620).map((c) => c.key);
    };
    expect(inView(fit)).toContain("memory");
    expect(fit.name).toBeGreaterThanOrEqual(FLEX_FLOOR_PX);
    expect(fit.name).toBeLessThan(FLEX_MIN_PX);
    // Never below the floor, even when that leaves a column off-screen.
    expect(fitColumns(pods, 500).name).toBeGreaterThanOrEqual(FLEX_FLOOR_PX);
  });

  it("narrows a pinned long name no further than FLEX_MIN_PX to bring columns into view", () => {
    const col = (key: string, px: number, flex = false, high = false) => ({
      key,
      px,
      min: 56,
      max: Infinity,
      flex,
      priority: high ? ("high" as const) : ("normal" as const),
      locked: false,
    });
    const pods = [
      col("name", 300, true, true),
      col("ready", 80),
      col("status", 110),
      col("restarts", 90),
      col("cpu", 90),
      col("memory", 100),
    ];
    const fit = fitColumns(pods, 560);
    let x = 0;
    const inView = pods.filter((c) => (x += fit[c.key]) <= 560);
    expect(inView.map((c) => c.key)).toContain("cpu");
    expect(fit.name).toBeGreaterThanOrEqual(FLEX_MIN_PX);
    expect(fit.name).toBeLessThan(300);
  });

  it("never changes a width the user set", () => {
    const locked = natural.map((c) =>
      c.key === "query" ? { ...c, px: 600, locked: true } : c,
    );
    expect(fitColumns(locked, 500).query).toBe(600);
  });

  it("only snaps short columns to the edge when they overflow", () => {
    const short = natural.filter((c) => !c.flex);
    const fit = fitColumns(short, 300);
    let x = 0;
    for (const c of short) {
      expect(fit[c.key]).toBeGreaterThanOrEqual(c.min);
      expect(x < 300 && x + fit[c.key] > 300).toBe(false);
      x += fit[c.key];
    }
    expect(fitColumns(natural, 0).query).toBe(natural[3].px);
  });
});

describe("useColumnLayout widths", () => {
  function setup(available: number) {
    let saved: ColumnLayoutState = {};
    const layout = useColumnLayout({
      columns: ref(processlist),
      rows: ref(rows),
      render: text,
      state: () => saved,
      save: (s) => (saved = s),
      available: () => available,
    });
    return { layout, saved: () => saved };
  }

  it("fits the visible columns into the grid's width", async () => {
    const { layout } = setup(900);
    await nextTick();
    const total = processlist.reduce((n, c) => n + layout.widthOf(c.key), 0);
    expect(total).toBeLessThanOrEqual(900);
  });

  it("autofit all drops the widths the user set and persists that", async () => {
    const { layout, saved } = setup(900);
    await nextTick();
    layout.setWidth("id", 300);
    expect(saved().widths?.id).toBe(300);
    layout.autoFitAll();
    expect(saved().widths).toBeUndefined();
    expect(layout.widthOf("id")).toBeLessThan(120);
  });
});

describe("column hints", () => {
  it("a declared width on long text is the preferred width and still flexes", () => {
    const query = autoColumnWidth(
      { ...processlist[3], width: "28rem" },
      rows,
      text,
    );
    expect(query).toMatchObject({ px: 448, flex: true });
    const fit = fitColumns(
      [
        { key: "query", ...query, locked: false },
        {
          key: "state",
          ...autoColumnWidth(processlist[4], rows, text),
          locked: false,
        },
      ],
      400,
    );
    expect(fit.query + fit.state).toBeLessThanOrEqual(400);
    expect(fit.query).toBeGreaterThanOrEqual(FLEX_MIN_PX);
    expect(fit.query).toBeLessThan(448);
  });

  it("bounds content widths and growth by minWidth and maxWidth", () => {
    const id = autoColumnWidth(
      { ...processlist[0], minWidth: "10rem" },
      rows,
      text,
    );
    expect(id.px).toBe(160);
    const query = autoColumnWidth(
      { ...processlist[3], maxWidth: "300px" },
      rows,
      text,
    );
    expect(query.px).toBe(300);
    expect(fitColumns([{ key: "q", ...query, locked: false }], 1200).q).toBe(
      300,
    );
  });

  it("shrinks low-priority columns first and never shrinks high ones", () => {
    const col = (
      key: string,
      px: number,
      priority: "low" | "normal" | "high",
      flex = false,
    ) => ({
      key,
      px,
      flex,
      priority,
      min: 60,
      max: Infinity,
      locked: false,
    });
    const cols = [
      col("name", 300, ColumnPriority.High, true),
      col("ports", 200, ColumnPriority.Low),
      col("image", 400, "normal", true),
      col("state", 100, "normal"),
    ];
    const fit = fitColumns(cols, 860);
    expect(fit.name).toBe(300);
    expect(fit.state).toBe(100);
    expect(fit.image).toBe(400);
    expect(fit.ports).toBe(60);
    const tighter = fitColumns(cols, 700);
    expect(tighter.ports).toBe(60);
    expect(tighter.image).toBe(FLEX_MIN_PX + 60);
  });
});

describe("middleEllipsis", () => {
  const ref =
    "alpine:3.20@sha256:d9e853e87e55526f6b2917df91a2115c36dd7c696a35be12163d44e6e2a4b6bc";
  it("keeps the head and the tail within the width", () => {
    const cut = middleEllipsis(ref, 200);
    expect(cut).toContain("…");
    expect(cut.startsWith("alpine:3")).toBe(true);
    expect(cut.endsWith("b6bc")).toBe(true);
    expect(textWidth(cut)).toBeLessThanOrEqual(200);
  });
  it("leaves values that fit alone", () => {
    expect(middleEllipsis("alpine:3.20", 400)).toBe("alpine:3.20");
  });
});

describe("datetime columns", () => {
  it("are as wide as their content and never shrink below it", () => {
    const col: ColumnSpec = {
      key: "created",
      label: "Created",
      type: ColumnType.DateTime,
    };
    const sample: Row[] = [{ created: "Mar 4, 2024, 09:15:00" }];
    const w = autoColumnWidth(col, sample, text);
    expect(w.px).toBeGreaterThanOrEqual(textWidth("Mar 4, 2024, 09:15:00"));
    expect(w.min).toBe(w.px);
    const fit = fitColumns(
      [{ key: "created", ...w, priority: "low", locked: false }],
      50,
    );
    expect(fit.created).toBe(w.px);
  });
});
