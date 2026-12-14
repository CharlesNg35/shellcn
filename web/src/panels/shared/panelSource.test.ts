import { describe, expect, it, vi } from "vitest";

const fetchDoc = vi.hoisted(() => vi.fn(async () => ({ ok: true })));
vi.mock("@/api/dataSource", () => ({ fetchDoc }));

import { fetchPanelDoc, panelSourceKey } from "./panelSource";

const resource = { kind: "pod", name: "web", uid: "u1" };

describe("panelSource", () => {
  it("loads the source against the panel's resource and record, its failure shown in place", async () => {
    const source = {
      routeId: "pods.get",
      params: { name: "{{resource.name}}" },
    };
    await expect(
      fetchPanelDoc(
        { connectionId: "c1", resource, record: { id: 7 } },
        source,
      ),
    ).resolves.toEqual({ ok: true });
    expect(fetchDoc).toHaveBeenCalledWith(
      "c1",
      source,
      { resource, record: { id: 7 } },
      { inlineErrors: true },
    );
  });

  it("keys on connection, resource, route, params and record", () => {
    const base = {
      connectionId: "c1",
      resource,
      source: { routeId: "r", params: { a: "1" } },
      record: { id: 1 },
    };
    const key = panelSourceKey(base).join("|");
    expect(panelSourceKey({ ...base }).join("|")).toBe(key);
    for (const changed of [
      { connectionId: "c2" },
      { resource: { ...resource, uid: "u2" } },
      { source: { routeId: "r2", params: { a: "1" } } },
      { source: { routeId: "r", params: { a: "2" } } },
      { record: { id: 2 } },
    ])
      expect(panelSourceKey({ ...base, ...changed }).join("|")).not.toBe(key);
  });
});
