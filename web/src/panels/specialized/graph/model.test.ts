import { describe, expect, it } from "vitest";
import {
  HEADER_H,
  MAX_NODE_FIELDS,
  ROW_H,
  edgeColor,
  fieldKeys,
  hubNeighbourhood,
  mergeGraph,
  sliceGraph,
  toFlowEdges,
  toFlowNodes,
} from "./model";
import { normalizePayload } from "./useGraphSource";
import type { GraphNode } from "./types";

describe("toFlowNodes", () => {
  it("renders fielded nodes as record boxes and plain nodes as default", () => {
    const nodes: GraphNode[] = [
      {
        id: "orders",
        label: "orders",
        fields: [
          { name: "id", key: "pk" },
          { name: "customer_id", key: "fk" },
        ],
      },
      { id: "n1", label: "Person" },
    ];
    const out = toFlowNodes(nodes, [], new Map([["orders", { x: 5, y: 6 }]]));
    expect(out[0].type).toBe("record");
    expect(out[0].position).toEqual({ x: 5, y: 6 });
    expect(out[1].type).toBe("default");
    expect(out[1].ariaLabel).toContain("Person");
  });

  it("lists the fields that anchor edges so the node renders their handles", () => {
    const nodes: GraphNode[] = [
      { id: "orders", fields: [{ name: "id" }, { name: "customer_id" }] },
      { id: "customers", fields: [{ name: "id" }] },
    ];
    const edges = [
      {
        source: "orders",
        target: "customers",
        sourceField: "customer_id",
        targetField: "id",
      },
    ];
    const out = toFlowNodes(nodes, edges, new Map());
    expect(out[0].data.outFields).toEqual(["customer_id"]);
    expect(out[1].data.inFields).toEqual(["id"]);
  });

  it("declares record anchors and size up front so off-screen nodes never mount to be measured", () => {
    const nodes: GraphNode[] = [
      { id: "orders", fields: [{ name: "id" }, { name: "customer_id" }] },
      { id: "customers", fields: [{ name: "id" }] },
      { id: "n1", label: "Person" },
    ];
    const edges = [
      {
        source: "orders",
        target: "customers",
        sourceField: "customer_id",
        targetField: "id",
      },
    ];
    const [orders, customers, plain] = toFlowNodes(nodes, edges, new Map());
    expect(orders.initialWidth).toBe(240);
    expect(orders.initialHeight).toBe(HEADER_H + 2 * ROW_H + 2);
    const middle = (HEADER_H + 2 * ROW_H + 2) / 2;
    expect(orders.handles).toEqual([
      {
        id: null,
        type: "target",
        position: "left",
        x: -2.5,
        y: middle - 3.5,
        width: 7,
        height: 7,
      },
      {
        id: null,
        type: "source",
        position: "right",
        x: 235.5,
        y: middle - 3.5,
        width: 7,
        height: 7,
      },
      {
        id: "out:customer_id",
        type: "source",
        position: "right",
        x: 236,
        y: 1 + HEADER_H + ROW_H + ROW_H / 2 - 3,
        width: 6,
        height: 6,
      },
    ]);
    expect(customers.handles?.[2]).toMatchObject({
      id: "in:id",
      type: "target",
      x: -2,
      y: 1 + HEADER_H + ROW_H / 2 - 3,
    });
    expect(plain.handles).toBeUndefined();
    expect(plain.initialWidth).toBeGreaterThan(0);
  });
});

describe("toFlowEdges", () => {
  const nodes: GraphNode[] = [
    {
      id: "a",
      fields: Array.from({ length: MAX_NODE_FIELDS + 5 }, (_, i) => ({
        name: `f${i}`,
      })),
    },
    { id: "b", fields: [{ name: "id" }] },
  ];

  it("anchors foreign keys on field handles", () => {
    const [edge] = toFlowEdges(
      nodes,
      [{ source: "a", target: "b", sourceField: "f1", targetField: "id" }],
      new Set(),
    );
    expect(edge.sourceHandle).toBe("out:f1");
    expect(edge.targetHandle).toBe("in:id");
    expect(edge.markerEnd).toBeTruthy();
  });

  it("falls back to the node handle for fields that are not rendered", () => {
    const [edge] = toFlowEdges(
      nodes,
      [
        {
          source: "a",
          target: "b",
          sourceField: `f${MAX_NODE_FIELDS + 2}`,
          targetField: "missing",
        },
      ],
      new Set(),
    );
    expect(edge.sourceHandle).toBeUndefined();
    expect(edge.targetHandle).toBeUndefined();
  });

  it("hides edges whose label is filtered out without dropping them", () => {
    const out = toFlowEdges(
      nodes,
      [
        { source: "a", target: "b", label: "x" },
        { source: "b", target: "a", label: "y" },
      ],
      new Set(["x"]),
    );
    expect(out.map((e) => e.hidden)).toEqual([true, false]);
  });

  it("drops edge labels from the DOM on dense graphs", () => {
    const many = Array.from({ length: 100 }, () => ({
      source: "a",
      target: "b",
      label: "fk",
    }));
    expect(toFlowEdges(nodes, many, new Set())[0].label).toBeUndefined();
    expect(toFlowEdges(nodes, many.slice(0, 2), new Set())[0].label).toBe("fk");
  });

  it("gives edges unique ids even without server ids", () => {
    const out = toFlowEdges(
      nodes,
      [
        { source: "a", target: "b" },
        { source: "a", target: "b" },
      ],
      new Set(),
    );
    expect(new Set(out.map((e) => e.id)).size).toBe(2);
  });
});

describe("sliceGraph", () => {
  const big = {
    nodes: [
      ...Array.from({ length: 30 }, (_, i) => ({ id: `big${i}` })),
      ...Array.from({ length: 5 }, (_, i) => ({ id: `small${i}` })),
      ...Array.from({ length: 20 }, (_, i) => ({ id: `lone${i}` })),
    ],
    edges: [
      ...Array.from({ length: 29 }, (_, i) => ({
        source: `big${i + 1}`,
        target: `big${Math.floor(i / 2)}`,
      })),
      ...Array.from({ length: 4 }, (_, i) => ({
        source: `small${i + 1}`,
        target: "small0",
      })),
    ],
  };

  it("returns everything when under the limit", () => {
    const out = sliceGraph(big, 100);
    expect(out.nodes).toHaveLength(55);
    expect(out.total).toBe(55);
  });

  it("keeps the largest connected groups and drops unlinked nodes first", () => {
    const out = sliceGraph(big, 35);
    expect(out.total).toBe(55);
    expect(out.nodes).toHaveLength(35);
    expect(out.nodes.every((n) => !n.id.startsWith("lone"))).toBe(true);
    const ids = new Set(out.nodes.map((n) => n.id));
    expect(out.edges.every((e) => ids.has(e.source) && ids.has(e.target))).toBe(
      true,
    );
  });

  it("keeps a partially shown component connected", () => {
    const out = sliceGraph(big, 10);
    const ids = new Set(out.nodes.map((n) => n.id));
    for (const id of ids) {
      if (id === "big0") continue;
      expect(out.edges.some((e) => e.source === id || e.target === id)).toBe(
        true,
      );
    }
  });
});

describe("mergeGraph", () => {
  it("merges an expanded neighbourhood without duplicating nodes or edges", () => {
    const merged = mergeGraph(
      {
        nodes: [{ id: "a" }, { id: "b" }],
        edges: [{ id: "e1", source: "a", target: "b" }],
      },
      {
        nodes: [{ id: "b" }, { id: "c" }],
        edges: [
          { id: "e1", source: "a", target: "b" },
          { id: "e2", source: "b", target: "c" },
        ],
      },
    );
    expect(merged.nodes.map((n) => n.id).sort()).toEqual(["a", "b", "c"]);
    expect(merged.edges.map((e) => e.id).sort()).toEqual(["e1", "e2"]);
  });

  it("stops at the node ceiling and drops edges to nodes it left out", () => {
    const merged = mergeGraph(
      { nodes: [{ id: "a" }] },
      {
        nodes: [{ id: "b" }, { id: "c" }],
        edges: [
          { source: "a", target: "b" },
          { source: "a", target: "c" },
        ],
      },
      2,
    );
    expect(merged.truncated).toBe(true);
    expect(merged.edges).toEqual([{ source: "a", target: "b" }]);
  });
});

describe("normalizePayload", () => {
  it("drops malformed and duplicate nodes and dangling edges", () => {
    const out = normalizePayload({
      nodes: [{ id: "a" }, { id: "a" }, { label: "no id" }, null, { id: "b" }],
      edges: [
        { source: "a", target: "b" },
        { source: "a", target: "ghost" },
        null,
      ],
    });
    expect(out.nodes?.map((n) => n.id)).toEqual(["a", "b"]);
    expect(out.edges).toHaveLength(1);
  });

  it("tolerates a null document", () => {
    expect(normalizePayload(null)).toEqual({ nodes: [], edges: [] });
  });
});

describe("helpers", () => {
  it("reads combined primary and foreign key markers", () => {
    expect(fieldKeys({ name: "x", key: "pk,fk" })).toEqual({
      pk: true,
      fk: true,
    });
    expect(fieldKeys({ name: "x" })).toEqual({ pk: false, fk: false });
  });

  it("colors edges of the same label identically", () => {
    expect(edgeColor("KNOWS")).toBe(edgeColor("KNOWS"));
    expect(edgeColor(undefined)).toBe("#94a3b8");
  });
});

describe("hubNeighbourhood", () => {
  it("frames the most connected node with its direct neighbours", () => {
    const nodes = ["a", "b", "c", "d", "e"].map((id) => ({ id }));
    const edges = [
      { source: "a", target: "b" },
      { source: "c", target: "b" },
      { source: "b", target: "d" },
      { source: "d", target: "e" },
    ];
    expect(hubNeighbourhood(nodes, edges).sort()).toEqual(["a", "b", "c", "d"]);
  });

  it("falls back to the first node of an edgeless graph", () => {
    expect(hubNeighbourhood([{ id: "x" }, { id: "y" }], [])).toEqual(["x"]);
  });
});
