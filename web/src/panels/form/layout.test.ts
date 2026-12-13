import { describe, expect, it } from "vitest";
import type { Field } from "@/types/projection";
import { needsWideDialog } from "./layout";

const columns: Field = {
  key: "columns",
  label: "Columns",
  type: "array",
  layout: "table",
  item: { key: "c", label: "C", type: "object", fields: [] },
};

describe("needsWideDialog", () => {
  it("is true when any field, however nested, lays out a table", () => {
    const nested: Field = {
      key: "spec",
      label: "Spec",
      type: "object",
      fields: [columns],
    };
    expect(needsWideDialog({ groups: [{ name: "g", fields: [nested] }] })).toBe(
      true,
    );
  });

  it("is false for plain forms and for no form", () => {
    expect(
      needsWideDialog({
        groups: [{ name: "g", fields: [{ ...columns, layout: undefined }] }],
      }),
    ).toBe(false);
    expect(needsWideDialog(undefined)).toBe(false);
  });
});
