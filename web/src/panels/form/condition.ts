import { Operator, type Condition, type Rule } from "@/types/projection";

// These semantics mirror the server (sdk/plugin/condition.go) and are pinned by
// the shared vectors in sdk/plugin/testdata/conditions.json.

type Values = Record<string, unknown>;

export function isPlainObject(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

// isEmpty treats nullish, whitespace-only strings, and empty lists or objects
// as empty.
export function isEmpty(v: unknown): boolean {
  if (v === undefined || v === null) return true;
  if (typeof v === "string") return v.trim() === "";
  if (Array.isArray(v)) return v.length === 0;
  if (isPlainObject(v)) return Object.keys(v).length === 0;
  return false;
}

// resolveField reads a rule field, supporting dotted paths (e.g. "can.delete").
// An exact key wins first, so existing flat keys keep working unchanged.
export function resolveField(values: Values, path: string): unknown {
  if (path in values) return values[path];
  let cur: unknown = values;
  for (const seg of path.split(".")) {
    if (!isPlainObject(cur)) return undefined;
    cur = cur[seg];
  }
  return cur;
}

// scalarString is the canonical text of a value, so 22 equals "22" and true
// equals "true" exactly as on the server.
export function scalarString(v: unknown): string {
  if (v === undefined || v === null) return "";
  if (typeof v === "string") return v;
  if (typeof v === "boolean") return v ? "true" : "false";
  if (typeof v === "number") return Object.is(v, -0) ? "0" : String(v);
  try {
    return JSON.stringify(v) ?? "";
  } catch {
    return "";
  }
}

export function looseEqual(a: unknown, b: unknown): boolean {
  return scalarString(a) === scalarString(b);
}

function asList(v: unknown): unknown[] {
  return Array.isArray(v) ? v : [v];
}

export function inList(value: unknown, list: unknown): boolean {
  return asList(list).some((item) => looseEqual(value, item));
}

export function toNumber(v: unknown): number | null {
  if (typeof v === "number") return Number.isFinite(v) ? v : null;
  if (typeof v !== "string") return null;
  const s = v.trim();
  if (s === "") return null;
  const n = Number(s);
  return Number.isFinite(n) ? n : null;
}

function compare(op: Rule["op"], a: unknown, b: unknown): boolean {
  const x = toNumber(a);
  const y = toNumber(b);
  if (x === null || y === null) return false;
  switch (op) {
    case Operator.Gt:
      return x > y;
    case Operator.Lt:
      return x < y;
    case Operator.Gte:
      return x >= y;
    case Operator.Lte:
      return x <= y;
    default:
      return false;
  }
}

export function evalRule(rule: Rule, values: Values): boolean {
  const v = resolveField(values, rule.field);
  switch (rule.op) {
    case Operator.Eq:
      return looseEqual(v, rule.value);
    case Operator.Neq:
      return !looseEqual(v, rule.value);
    case Operator.In:
      return inList(v, rule.value);
    case Operator.Nin:
      return !inList(v, rule.value);
    case Operator.Empty:
      return isEmpty(v);
    case Operator.NotEmpty:
      return !isEmpty(v);
    case Operator.Gt:
    case Operator.Lt:
    case Operator.Gte:
    case Operator.Lte:
      return compare(rule.op, v, rule.value);
    case Operator.Contains:
      return Array.isArray(v)
        ? inList(rule.value, v)
        : scalarString(v).includes(scalarString(rule.value));
    default:
      return false;
  }
}

export function isVisible(
  cond: Condition | undefined,
  values: Values,
): boolean {
  if (!cond) return true;
  if (cond.allOf && !cond.allOf.every((r) => evalRule(r, values))) return false;
  if (cond.anyOf?.length && !cond.anyOf.some((r) => evalRule(r, values))) {
    return false;
  }
  if (cond.all && !cond.all.every((c) => isVisible(c, values))) return false;
  if (cond.any?.length && !cond.any.some((c) => isVisible(c, values))) {
    return false;
  }
  return !(cond.not && isVisible(cond.not, values));
}
