import { describe, expect, it } from "vitest";
import { detailListParams } from "./detailRowRefresh";

const table = (name: string, namespace = "public") => ({
  kind: "table",
  scope: "app",
  namespace,
  name,
  uid: `app.${namespace}.${name}`,
});
const scoped = { database: "app", schema: "public" };

describe("detailListParams", () => {
  it("takes the params of the list the detail was opened from", () => {
    expect(
      detailListParams({ kind: "list", params: scoped }, table("orders")),
    ).toEqual(scoped);
  });

  it("takes the tree node's params when it names them", () => {
    expect(detailListParams(undefined, table("orders"), scoped)).toEqual(
      scoped,
    );
  });

  it("inherits a parent detail's params for the same kind in the same place", () => {
    const parent = {
      kind: "detail" as const,
      ref: table("orders"),
      listParams: scoped,
    };
    expect(detailListParams(parent, table("customers"))).toEqual(scoped);
    expect(detailListParams(parent, table("events", "audit"))).toBeUndefined();
    expect(
      detailListParams(parent, { ...table("x"), kind: "view" }),
    ).toBeUndefined();
  });
});
