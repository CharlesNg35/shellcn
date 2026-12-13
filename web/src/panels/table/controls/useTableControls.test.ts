import { describe, it, expect, beforeEach } from "vitest";
import type { TableControl } from "@/types/projection";
import {
  controlParams,
  useTableControls,
  withParams,
} from "./useTableControls";

beforeEach(() => localStorage.clear());

const toggle: TableControl = {
  param: "state",
  label: "Active only",
  on: "active",
  default: "active",
};
const select: TableControl = {
  param: "kind",
  label: "Kind",
  type: "select",
  options: [{ value: "" }, { value: "user" }],
};

describe("useTableControls", () => {
  it("starts from each control's default and leaves empty values out", () => {
    const c = useTableControls(
      () => [toggle, select],
      () => "k",
    );
    expect(c.params.value).toEqual({ state: "active" });
    c.set(select, "user");
    c.setToggle(toggle, false);
    expect(c.params.value).toEqual({ kind: "user" });
  });

  it("remembers choices per key", () => {
    useTableControls(
      () => [toggle],
      () => "a",
    ).setToggle(toggle, false);
    expect(
      useTableControls(
        () => [toggle],
        () => "a",
      ).params.value,
    ).toEqual({});
    expect(
      useTableControls(
        () => [toggle],
        () => "b",
      ).params.value,
    ).toEqual({ state: "active" });
  });

  it("drops a remembered value the control no longer offers", () => {
    localStorage.setItem(
      "shellcn:table-controls",
      JSON.stringify({ k: { state: "running", kind: "group" } }),
    );
    const c = useTableControls(
      () => [toggle, select],
      () => "k",
    );
    expect(c.params.value).toEqual({ state: "active" });
  });

  it("merges control params over the source params without touching it", () => {
    const source = { routeId: "r", params: { db: "shop", state: "x" } };
    expect(withParams(source, { state: "active" })).toEqual({
      routeId: "r",
      params: { db: "shop", state: "active" },
    });
    expect(withParams(source, {})).toBe(source);
    expect(source.params.state).toBe("x");
    expect(controlParams([toggle], () => "")).toEqual({});
  });
});
