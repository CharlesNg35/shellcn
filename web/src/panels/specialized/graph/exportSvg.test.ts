import { describe, expect, it } from "vitest";
import { buildGraphSvg } from "./exportSvg";
import { HEADER_H, ROW_H } from "./model";
import type { GraphNode, Point } from "./types";
import {
  MAX_RASTER_PIXELS,
  MAX_RASTER_SIDE,
  rasterScale,
} from "./useGraphExport";

const orders: GraphNode = {
  id: "orders",
  label: "public.orders",
  fields: [
    { name: "id", type: "bigint", key: "pk" },
    { name: "customer_id", type: "bigint", key: "fk" },
  ],
};
const customers: GraphNode = {
  id: "customers",
  label: "public.customers",
  fields: [{ name: "id", type: "bigint", key: "pk" }],
};

function positions(entries: [string, Point][]): Map<string, Point> {
  return new Map(entries);
}

function parse(svg: string): Document {
  return new DOMParser().parseFromString(svg, "image/svg+xml");
}

describe("buildGraphSvg", () => {
  const input = {
    nodes: [orders, customers],
    edges: [
      {
        source: "orders",
        target: "customers",
        label: "customer_id",
        sourceField: "customer_id",
        targetField: "id",
      },
    ],
    positions: positions([
      ["orders", { x: 100, y: 50 }],
      ["customers", { x: 500, y: 50 }],
    ]),
    hidden: new Set<string>(),
    vertical: false,
    dark: false,
  };

  it("draws every card with its fields, types and key markers", () => {
    const doc = parse(buildGraphSvg(input).svg);
    expect(doc.querySelector("parsererror")).toBeNull();
    const text = [...doc.querySelectorAll("text")].map((t) => t.textContent);
    expect(text).toEqual(
      expect.arrayContaining([
        "public.orders",
        "customer_id",
        "bigint",
        "public.customers",
      ]),
    );
    const titles = [...doc.querySelectorAll("title")].map((t) => t.textContent);
    expect(titles.filter((t) => t === "primary key")).toHaveLength(2);
    expect(titles.filter((t) => t === "foreign key")).toHaveLength(1);
  });

  it("frames the graph tightly and anchors edges on their field rows", () => {
    const graph = buildGraphSvg(input);
    expect(graph.width).toBe(500 + 240 - 100 + 64);
    const path = parse(graph.svg).querySelector("path[marker-end]")!;
    const d = path.getAttribute("d")!;
    const start = d.match(/^M\s*([\d.]+)[ ,]([\d.]+)/)!;
    expect(Number(start[1])).toBeCloseTo(32 + 240);
    expect(Number(start[2])).toBeCloseTo(32 + HEADER_H + ROW_H + ROW_H / 2);
  });

  it("leaves out filtered edges and escapes markup in names", () => {
    const graph = buildGraphSvg({
      ...input,
      nodes: [{ ...orders, label: "<script>&" }, customers],
      hidden: new Set(["customer_id"]),
    });
    expect(graph.svg).not.toContain("<script>");
    expect(graph.svg).toContain("&lt;script&gt;&amp;");
    expect(parse(graph.svg).querySelector("path[marker-end]")).toBeNull();
  });

  it("stays well-formed XML when names hold control characters", () => {
    const graph = buildGraphSvg({
      ...input,
      nodes: [
        { ...orders, label: "public.or\u0001ders\u001F" },
        {
          ...customers,
          fields: [{ name: "i\u0000d", type: "big\u0008int", key: "pk" }],
        },
      ],
    });
    const doc = parse(graph.svg);
    expect(doc.querySelector("parsererror")).toBeNull();
    expect(doc.documentElement.textContent).toContain("public.or\uFFFDders");
  });

  it("uses the dark palette in dark mode", () => {
    expect(buildGraphSvg({ ...input, dark: true }).background).toBe("#0b1120");
  });

  it("builds 1500 record cards quickly", () => {
    const nodes: GraphNode[] = Array.from({ length: 1500 }, (_, i) => ({
      id: `t${i}`,
      fields: Array.from({ length: 8 }, (_, f) => ({
        name: `col_${f}`,
        type: "bigint",
      })),
    }));
    const t = performance.now();
    const graph = buildGraphSvg({
      ...input,
      nodes,
      edges: nodes.slice(1).map((n, i) => ({ source: n.id, target: `t${i}` })),
      positions: positions(
        nodes.map((n, i) => [n.id, { x: (i % 40) * 300, y: (i / 40) * 260 }]),
      ),
    });
    expect(performance.now() - t).toBeLessThan(1000);
    expect(graph.svg.length).toBeGreaterThan(0);
  });
});

describe("rasterScale", () => {
  it("keeps double density for small graphs", () => {
    expect(rasterScale(1000, 800)).toBe(2);
  });

  it("stays within the pixel and side limits for huge graphs", () => {
    for (const [w, h] of [
      [30000, 20000],
      [60000, 400],
    ]) {
      const scale = rasterScale(w, h);
      expect(w * scale * h * scale).toBeLessThanOrEqual(MAX_RASTER_PIXELS + 1);
      expect(Math.max(w, h) * scale).toBeLessThanOrEqual(MAX_RASTER_SIDE + 1);
    }
  });
});
