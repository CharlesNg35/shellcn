import type { DataSource } from "./core";

export const FieldType = {
  Text: "text",
  Email: "email",
  Url: "url",
  Tel: "tel",
  Number: "number",
  // Decimal holds a number as its exact text, for values a JS number would
  // round (bigint, numeric); the control is a text input with decimal input.
  Decimal: "decimal",
  Stepper: "stepper",
  Slider: "slider",
  Password: "password",
  Select: "select",
  Radio: "radio",
  MultiSelect: "multiselect",
  File: "file",
  Toggle: "toggle",
  Textarea: "textarea",
  Json: "json",
  Duration: "duration",
  CredentialRef: "credential_ref",
  Object: "object",
  Array: "array",
  AutoComplete: "autocomplete",
  Map: "map",
} as const;
export type FieldType = (typeof FieldType)[keyof typeof FieldType];

export interface Option {
  label: string;
  value: string | number | boolean;
}

export type CredentialKind = string;

export interface CredentialKindInfo {
  kind: CredentialKind;
  label: string;
  fields: Field[];
  compatibleProtocols?: string[];
}

export interface CredentialSelector {
  kind: CredentialKind;
  protocols?: string[];
}

export const Operator = {
  Eq: "eq",
  Neq: "neq",
  In: "in",
  Nin: "nin",
  Empty: "empty",
  NotEmpty: "notEmpty",
  Gt: "gt",
  Lt: "lt",
  Gte: "gte",
  Lte: "lte",
  Contains: "contains",
} as const;
export type Operator = (typeof Operator)[keyof typeof Operator];

export interface Rule {
  field: string;
  op: Operator;
  value?: unknown;
}

export interface Condition {
  allOf?: Rule[];
  anyOf?: Rule[];
  all?: Condition[];
  any?: Condition[];
  not?: Condition;
}

export const ValidatorType = {
  Min: "min",
  Max: "max",
  Regex: "regex",
  OneOf: "oneOf",
} as const;
export type ValidatorType = (typeof ValidatorType)[keyof typeof ValidatorType];

export interface Validator {
  type: ValidatorType;
  value?: unknown;
  message?: string;
}

export interface Field {
  key: string;
  label: string;
  type: FieldType;
  required?: boolean;
  secret?: boolean;
  public?: boolean;
  default?: unknown;
  placeholder?: string;
  help?: string;
  options?: Option[];
  optionsSource?: DataSource;
  optionValue?: string;
  optionLabel?: string;
  probe?: FieldProbe;
  credential?: CredentialSelector;
  // adminOnly: only a platform administrator may set or change this setting.
  adminOnly?: boolean;
  visibleWhen?: Condition;
  validators?: Validator[];
  step?: number;
  fields?: Field[];
  item?: Field;
  minItems?: number;
  maxItems?: number;
  itemLabel?: string;
  addLabel?: string;
  // layout "table" lays out array items as rows with their fields in columns.
  layout?: "table";
  keyLabel?: string;
  keyPlaceholder?: string;
}

export interface FieldProbe {
  label: string;
  confirmLabel?: string;
  requires?: string[];
  target?: string[];
  // exclusive: only the probe fills the field; the form shows it read-only.
  exclusive?: boolean;
}

export interface Group {
  name: string;
  fields: Field[];
}

export interface Schema {
  groups: Group[];
}
