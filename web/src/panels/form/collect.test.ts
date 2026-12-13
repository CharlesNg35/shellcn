import { describe, it, expect } from "vitest";
import { collectField } from "./collect";
import type { Field } from "@/types/projection";

describe("collectField", () => {
  it("excludes a hidden nested sub-field from the payload", () => {
    const field: Field = {
      key: "opts",
      label: "Options",
      type: "object",
      fields: [
        { key: "mode", label: "Mode", type: "select" },
        {
          key: "extra",
          label: "Extra",
          type: "text",
          visibleWhen: { allOf: [{ field: "mode", op: "eq", value: "adv" }] },
        },
      ],
    };
    expect(collectField(field, { mode: "basic", extra: "x" })).toEqual({
      value: { mode: "basic" },
      errors: [],
    });
  });

  it("collects a map field as an object and omits an empty optional map", () => {
    const m: Field = {
      key: "config",
      label: "Config",
      type: "map",
      item: { key: "v", label: "Value", type: "text" },
    };
    expect(collectField(m, { "retention.ms": "3600000" })).toEqual({
      value: { "retention.ms": "3600000" },
      errors: [],
    });
    expect(collectField(m, {})).toEqual({ value: undefined, errors: [] });
  });

  it("locates nested array errors by path", () => {
    const arr: Field = {
      key: "c",
      label: "C",
      type: "array",
      minItems: 2,
      item: {
        key: "i",
        label: "Col",
        type: "object",
        fields: [{ key: "name", label: "Name", type: "text", required: true }],
      },
    };
    expect(collectField(arr, [{}]).errors).toEqual([
      { field: "c", path: "c", message: "Add at least 2." },
      { field: "c", path: "c[0].name", message: "Name is required." },
    ]);
    expect(collectField(arr, [{ name: "a" }, { name: "b" }])).toEqual({
      value: [{ name: "a" }, { name: "b" }],
      errors: [],
    });
  });

  it("skips a pattern the browser cannot compile instead of throwing", () => {
    const f: Field = {
      key: "n",
      label: "N",
      type: "text",
      validators: [{ type: "regex", value: "([" }],
    };
    expect(collectField(f, "abc")).toEqual({ value: "abc", errors: [] });
  });

  it("refuses an empty list or object for a scalar field, as the gateway does", () => {
    const toggle: Field = { key: "all", label: "All", type: "toggle" };
    const text: Field = { key: "name", label: "Name", type: "text" };
    const multi: Field = { key: "keys", label: "Keys", type: "multiselect" };
    const messages = (f: Field, v: unknown) =>
      collectField(f, v).errors.map((e) => e.message);
    expect(messages(toggle, [])).toEqual(["Must be true or false."]);
    expect(messages(toggle, {})).toEqual(["Must be true or false."]);
    expect(messages(text, [])).toEqual(["Must be text."]);
    expect(messages(multi, [])).toEqual([]);
    expect(messages(text, "")).toEqual([]);
  });

  it("refuses a choice that is not a single value, as the gateway does", () => {
    const select: Field = { key: "ns", label: "Namespace", type: "select" };
    const multi: Field = { key: "dyn", label: "Items", type: "multiselect" };
    const messages = (f: Field, v: unknown) =>
      collectField(f, v).errors.map((e) => e.message);
    expect(messages(select, { $ne: "" })).toEqual(["Must be a single value."]);
    expect(messages(select, [])).toEqual(["Must be a single value."]);
    expect(messages(select, "default")).toEqual([]);
    expect(messages(multi, [{ $gt: "" }])).toEqual([
      "Each choice must be a single value.",
    ]);
    expect(messages(multi, ["a", 1])).toEqual([]);
  });
});
