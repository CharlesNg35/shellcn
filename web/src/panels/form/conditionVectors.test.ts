import { describe, expect, it } from "vitest";
import type { Condition, Field, Rule } from "@/types/projection";
import { evalRule, isVisible } from "./condition";
import { collectSchema, type FieldError } from "./collect";
import raw from "../../../../sdk/plugin/testdata/conditions.json?raw";

interface Vectors {
  rules: {
    name: string;
    rule: Rule;
    values: Record<string, unknown>;
    expected: boolean;
  }[];
  conditions: {
    name: string;
    condition: Condition;
    values: Record<string, unknown>;
    expected: boolean;
  }[];
  validation: {
    name: string;
    fields: Field[];
    values: Record<string, unknown>;
    context?: Record<string, unknown>;
    errors: FieldError[];
  }[];
}

const vectors = JSON.parse(raw) as Vectors;

// The browser never sends undeclared sub-fields, so the server-only
// "Unknown field." rejection cannot arise from a submitted form.
const UNKNOWN = "Unknown field.";

describe("shared condition vectors", () => {
  it("loads every section", () => {
    expect(vectors.rules.length).toBeGreaterThan(0);
    expect(vectors.conditions.length).toBeGreaterThan(0);
    expect(vectors.validation.length).toBeGreaterThan(0);
  });

  it.each(vectors.rules.map((c) => [c.name, c] as const))(
    "rule: %s",
    (_, c) => {
      expect(evalRule(c.rule, c.values)).toBe(c.expected);
    },
  );

  it.each(vectors.conditions.map((c) => [c.name, c] as const))(
    "condition: %s",
    (_, c) => {
      expect(isVisible(c.condition, c.values)).toBe(c.expected);
    },
  );

  it.each(vectors.validation.map((c) => [c.name, c] as const))(
    "validation: %s",
    (_, c) => {
      const { value, errors } = collectSchema(c.fields, c.values, c.context);
      expect(errors).toEqual(c.errors.filter((e) => e.message !== UNKNOWN));
      for (const e of c.errors.filter((x) => x.message === UNKNOWN)) {
        const [top, sub] = e.path.split(".");
        expect(value[top]).not.toHaveProperty(sub);
      }
    },
  );
});
