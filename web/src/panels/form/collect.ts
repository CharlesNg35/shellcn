import { numericError } from "@/lib/exactNumber";
import {
  FieldType,
  ValidatorType,
  type Field,
  type Validator,
} from "@/types/projection";
import {
  inList,
  isEmpty,
  isPlainObject,
  isVisible,
  looseEqual,
  scalarString,
} from "./condition";

// Validation mirrors the server (sdk/plugin/fieldvalidate.go) error for error,
// pinned by the shared vectors in sdk/plugin/testdata/conditions.json. The
// browser additionally builds the payload: hidden and undeclared sub-fields are
// dropped and blank optional objects are omitted.

export interface FieldError {
  field: string;
  path: string;
  message: string;
}

export interface Collected {
  value?: unknown;
  errors: FieldError[];
}

type Values = Record<string, unknown>;

export function requiredMessage(field: Field): string {
  return `${field.label || field.key} is required.`;
}

export function collectSchema(
  fields: Field[],
  values: Values,
  context: Values = {},
  skip: (field: Field) => boolean = () => false,
): { value: Values; errors: FieldError[] } {
  const conditionValues = { ...values, ...context };
  const out: Values = {};
  const errors: FieldError[] = [];
  for (const field of fields) {
    if (!isVisible(field.visibleWhen, conditionValues) || skip(field)) continue;
    const r = collectField(field, values[field.key]);
    errors.push(...r.errors);
    if (r.value !== undefined) out[field.key] = r.value;
  }
  return { value: out, errors };
}

export function collectField(field: Field, value: unknown): Collected {
  const errors: FieldError[] = [];
  const out = collect(field, value, field.key, (path, message) =>
    errors.push({ field: field.key, path, message }),
  );
  return { value: out, errors };
}

type Report = (path: string, message: string) => void;

function collect(
  field: Field,
  value: unknown,
  path: string,
  report: Report,
): unknown {
  switch (field.type) {
    case FieldType.Object:
      return collectObject(field, value, path, report);
    case FieldType.Array:
      return collectArray(field, value, path, report);
    case FieldType.Map:
      return collectMap(field, value, path, report);
    case FieldType.Json:
      return collectJson(field, value, path, report);
    case FieldType.File:
      if (field.required && isEmpty(value))
        report(path, requiredMessage(field));
      return value;
    default:
      return collectScalar(field, value, path, report);
  }
}

function collectScalar(
  field: Field,
  value: unknown,
  path: string,
  report: Report,
): unknown {
  if (isEmpty(value)) {
    // [] and {} count as blank but still reach a handler binding the field.
    const composite = typeof value === "object" && value !== null;
    const wrongType = composite ? typeError(field, value) : null;
    if (wrongType) report(path, wrongType);
    else if (field.required) report(path, requiredMessage(field));
    return value;
  }
  const msg = scalarError(field, value);
  if (msg) report(path, msg);
  return value;
}

function collectJson(
  field: Field,
  value: unknown,
  path: string,
  report: Report,
): unknown {
  let parsed = value;
  if (typeof value === "string") {
    const trimmed = value.trim();
    if (trimmed === "") {
      if (field.required) report(path, requiredMessage(field));
      return undefined;
    }
    try {
      parsed = JSON.parse(trimmed);
    } catch {
      report(path, "Enter valid JSON.");
      return undefined;
    }
  }
  return collectScalar(field, parsed, path, report);
}

// collectItem checks an array or map entry: the entry exists, so an object
// entry is validated even when blank.
function collectItem(
  field: Field,
  value: unknown,
  path: string,
  report: Report,
): unknown {
  return field.type === FieldType.Object
    ? collectObject(field, value, path, report, false)
    : collect(field, value, path, report);
}

function collectObject(
  field: Field,
  value: unknown,
  path: string,
  report: Report,
  omitBlank = true,
): unknown {
  const obj = value ?? {};
  if (!isPlainObject(obj)) {
    report(path, "Must be an object.");
    return undefined;
  }
  if (omitBlank && blankObject(field, obj)) {
    if (field.required) report(path, requiredMessage(field));
    return undefined;
  }
  const out: Values = {};
  for (const sub of field.fields ?? []) {
    if (!isVisible(sub.visibleWhen, obj)) continue;
    const v = collect(sub, obj[sub.key], `${path}.${sub.key}`, report);
    if (v !== undefined) out[sub.key] = v;
  }
  return out;
}

// blankObject reports whether every visible sub-field is empty, so an
// untouched optional object is omitted instead of failing its sub-fields.
export function blankObject(field: Field, obj: Values): boolean {
  return (field.fields ?? []).every((sub) => {
    if (!isVisible(sub.visibleWhen, obj)) return true;
    const v = obj[sub.key];
    if (sub.type === FieldType.Object && isPlainObject(v)) {
      return blankObject(sub, v);
    }
    return isEmpty(v);
  });
}

function collectArray(
  field: Field,
  value: unknown,
  path: string,
  report: Report,
): unknown {
  const list = value ?? [];
  if (!Array.isArray(list)) {
    report(path, "Must be a list.");
    return undefined;
  }
  if (list.length === 0) {
    if (field.required) report(path, requiredMessage(field));
    return list;
  }
  if (field.minItems && list.length < field.minItems) {
    report(path, `Add at least ${field.minItems}.`);
  }
  if (field.maxItems && list.length > field.maxItems) {
    report(path, `At most ${field.maxItems} allowed.`);
  }
  const item = field.item;
  if (!item) return list;
  return list.map((v, i) => collectItem(item, v, `${path}[${i}]`, report));
}

function collectMap(
  field: Field,
  value: unknown,
  path: string,
  report: Report,
): unknown {
  const obj = value ?? {};
  if (!isPlainObject(obj)) {
    report(path, "Must be a map.");
    return undefined;
  }
  const keys = Object.keys(obj).sort();
  if (keys.length === 0) {
    if (field.required) report(path, requiredMessage(field));
    return undefined;
  }
  const out: Values = {};
  for (const key of keys) {
    if (key.trim() === "") {
      report(path, "Keys cannot be blank.");
      continue;
    }
    out[key] = field.item
      ? collectItem(
          field.item,
          obj[key],
          `${path}[${JSON.stringify(key)}]`,
          report,
        )
      : obj[key];
  }
  return out;
}

const TEXT_TYPES: ReadonlySet<string> = new Set([
  FieldType.Text,
  FieldType.Email,
  FieldType.Url,
  FieldType.Tel,
  FieldType.Password,
  FieldType.Textarea,
  FieldType.Duration,
  FieldType.CredentialRef,
  FieldType.AutoComplete,
]);
const NUMBER_TYPES: ReadonlySet<string> = new Set([
  FieldType.Number,
  FieldType.Stepper,
  FieldType.Slider,
]);
const OPTION_TYPES: ReadonlySet<string> = new Set([
  FieldType.Select,
  FieldType.MultiSelect,
  FieldType.Radio,
]);

function typeError(field: Field, value: unknown): string | null {
  if (field.type === FieldType.CredentialRef && field.credential?.multiple) {
    if (!Array.isArray(value) || !value.every((v) => typeof v === "string")) {
      return "Must be a list of credentials.";
    }
    return null;
  }
  if (TEXT_TYPES.has(field.type) && typeof value !== "string") {
    return "Must be text.";
  }
  if (NUMBER_TYPES.has(field.type) && typeof value !== "number") {
    return "Must be a number.";
  }
  if (field.type === FieldType.Decimal) return numericError(value);
  if (field.type === FieldType.Toggle && typeof value !== "boolean") {
    return "Must be true or false.";
  }
  if (
    (field.type === FieldType.Select || field.type === FieldType.Radio) &&
    !isScalar(value)
  ) {
    return "Must be a single value.";
  }
  if (field.type === FieldType.MultiSelect) {
    if (!Array.isArray(value)) return "Must be a list.";
    if (!value.every(isScalar)) return "Each choice must be a single value.";
  }
  return null;
}

// isScalar is what a choice can be: an object such as {"$ne": ""} never is.
function isScalar(value: unknown): boolean {
  return (
    typeof value === "string" ||
    typeof value === "number" ||
    typeof value === "boolean"
  );
}

function optionsAllow(field: Field, value: unknown): boolean {
  const allowed = (item: unknown) =>
    (field.options ?? []).some((o) => looseEqual(o.value, item));
  if (field.type === FieldType.MultiSelect) {
    return (Array.isArray(value) ? value : []).every(allowed);
  }
  return allowed(value);
}

function scalarError(field: Field, value: unknown): string | null {
  const typed = typeError(field, value);
  if (typed) return typed;
  if (field.options?.length && OPTION_TYPES.has(field.type)) {
    if (!optionsAllow(field, value)) return "Invalid choice.";
  }
  for (const validator of field.validators ?? []) {
    const msg = validatorError(validator, value);
    if (msg) return validator.message || msg;
  }
  return null;
}

// compilePattern returns null for a pattern the browser cannot compile; the
// server is then the only judge, so the check is skipped instead of throwing.
export function compilePattern(pattern: unknown): RegExp | null {
  if (typeof pattern !== "string") return null;
  try {
    return new RegExp(pattern, "u");
  } catch {
    return null;
  }
}

function validatorError(v: Validator, value: unknown): string | null {
  switch (v.type) {
    case ValidatorType.Min:
    case ValidatorType.Max:
      return boundError(v, value);
    case ValidatorType.Regex: {
      const re = compilePattern(v.value);
      const text =
        typeof value === "string" ||
        typeof value === "number" ||
        typeof value === "boolean"
          ? scalarString(value)
          : null;
      return re && text !== null && !re.test(text) ? "Invalid format." : null;
    }
    case ValidatorType.OneOf:
      return inList(value, v.value) ? null : "Invalid choice.";
    default:
      return null;
  }
}

function boundError(v: Validator, value: unknown): string | null {
  if (typeof v.value !== "number") return null;
  const limit = v.value;
  const isMin = v.type === ValidatorType.Min;
  const out = (n: number) => (isMin ? n < limit : n > limit);
  const word = isMin ? "least" : "most";
  const bound = scalarString(v.value);
  if (typeof value === "number" && out(value)) {
    return `Must be at ${word} ${bound}.`;
  }
  if (typeof value === "string" && out([...value].length)) {
    return `Must be at ${word} ${bound} characters.`;
  }
  return null;
}
