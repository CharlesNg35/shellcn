import { FieldType, type Field, type Schema } from "@/types/projection";
import { interpolate, lookupRaw, type ResolveContext } from "@/api/dataSource";
import { isVisible } from "./condition";

// defaultForField seeds an initial value, recursing object sub-fields and the
// minItems rows of an array so a composite field renders ready to edit.
export function defaultForField(
  field: Field,
  ctx: ResolveContext = {},
): unknown {
  if (field.type === FieldType.Object) {
    const out: Record<string, unknown> = {};
    for (const sub of field.fields ?? []) {
      const d = defaultForField(sub, ctx);
      if (d !== undefined) out[sub.key] = d;
    }
    return out;
  }
  if (field.type === FieldType.Array) {
    const n = field.minItems ?? 0;
    return field.item
      ? Array.from({ length: n }, () =>
          defaultForField(field.item as Field, ctx),
        )
      : [];
  }
  if (field.type === FieldType.Map) {
    return resolveDefault(field.default ?? {}, ctx);
  }
  return resolveDefault(field.default, ctx);
}

function resolveDefault(value: unknown, ctx: ResolveContext): unknown {
  if (Array.isArray(value))
    return value.map((item) => resolveDefault(item, ctx));
  if (value && typeof value === "object") {
    return Object.fromEntries(
      Object.entries(value as Record<string, unknown>).map(([key, item]) => [
        key,
        resolveDefault(item, ctx),
      ]),
    );
  }
  if (typeof value !== "string" || !value.includes("${")) return value;
  const lone = value.match(/^\$\{([^}]+)\}$/);
  if (lone) {
    const raw = lookupRaw(lone[1].trim(), ctx);
    if (raw !== undefined && raw !== "") return raw;
  }
  try {
    return interpolate(value, ctx);
  } catch {
    return value;
  }
}

export function schemaDefaults(
  schema?: Schema | null,
  ctx: ResolveContext = {},
): Record<string, unknown> {
  const defaults: Record<string, unknown> = {};
  for (const group of schema?.groups ?? []) {
    for (const field of group.fields ?? []) {
      const d = defaultForField(field, ctx);
      if (d !== undefined) defaults[field.key] = d;
    }
  }
  return defaults;
}

export function mergeSchemaDefaults(
  schema: Schema | null | undefined,
  values?: Record<string, unknown> | null,
): Record<string, unknown> {
  return { ...schemaDefaults(schema), ...(values ?? {}) };
}

// requestValues is what a route handler effectively reads for a request body,
// mirroring the SDK's Schema.RequestValues: the values given, where null (and
// "" for a field with a default) counts as absent; then the defaults of
// fields the form shows, skipping templated ones; then absent toggles as
// false.
export function requestValues(
  schema: Schema | null | undefined,
  values?: Record<string, unknown> | null,
): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(values ?? {})) {
    if (value !== null && value !== undefined) out[key] = value;
  }
  const fields = (schema?.groups ?? []).flatMap((g) => g.fields ?? []);
  const defaulted: Field[] = [];
  for (const field of fields) {
    const usable = field.default != null && !templated(field.default);
    if (field.key in out && !(usable && out[field.key] === "")) continue;
    delete out[field.key];
    if (usable) {
      out[field.key] = field.default;
      defaulted.push(field);
    }
  }
  for (const field of defaulted) {
    if (field.visibleWhen && !isVisible(field.visibleWhen, out)) {
      delete out[field.key];
    }
  }
  for (const field of fields) {
    if (!(field.key in out) && field.type === FieldType.Toggle) {
      out[field.key] = false;
    }
  }
  return out;
}

function templated(value: unknown): boolean {
  if (typeof value === "string") return value.includes("${");
  if (Array.isArray(value)) return value.some(templated);
  if (value && typeof value === "object") {
    return Object.values(value as Record<string, unknown>).some(templated);
  }
  return false;
}
