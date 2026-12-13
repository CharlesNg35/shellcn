import { inject, provide, type InjectionKey, type Ref } from "vue";
import type { FieldError } from "./collect";

// FormContext is shared by every field of one SchemaForm instance: unique
// control ids, errors located by field path, extra row-level checks that
// composite fields contribute at submit time, and the label of the option each
// field's value matches, which a confirm names as ${option.key}.
export interface FormContext {
  id: string;
  submitted: Ref<boolean>;
  errorFor: (path: string) => string | undefined;
  clearError: (path: string) => void;
  registerCheck: (key: symbol, check: () => FieldError[]) => () => void;
  setOptionLabel: (path: string, label: string | undefined) => void;
  // adminOnlyLocked shows admin-only settings read-only (the user is not an
  // administrator); the server refuses their change either way.
  adminOnlyLocked?: Ref<boolean>;
  // probeRequest asks the probe of one field to run, as the next step of a
  // save refused only over fields that probe fills.
  probeRequest?: Ref<{ key: string; at: number } | null>;
}

// ProbeContext is what a field probe needs from its form: the non-secret
// values entered so far, field labels for prerequisites, and how the
// connection would be reached.
export interface ProbeContext {
  protocol: string;
  values: Record<string, unknown>;
  labels: Record<string, string>;
  transport?: string;
  connectionId?: string | null;
}

const FORM_CONTEXT: InjectionKey<FormContext> = Symbol("form-context");

export function provideFormContext(ctx: FormContext): void {
  provide(FORM_CONTEXT, ctx);
}

export function useFormContext(): FormContext | null {
  return inject(FORM_CONTEXT, null);
}

// controlIdFor turns a field path (e.g. `rules[1].name`) into a DOM-safe id
// scoped to one form instance.
export function controlIdFor(formId: string, path: string): string {
  return `${formId}-${path.replace(/[^A-Za-z0-9_-]+/g, "_")}`;
}

export function childPath(parent: string, key: string): string {
  return `${parent}.${key}`;
}

export function itemPath(parent: string, index: number): string {
  return `${parent}[${index}]`;
}

export function entryPath(parent: string, key: string): string {
  return `${parent}[${JSON.stringify(key)}]`;
}
