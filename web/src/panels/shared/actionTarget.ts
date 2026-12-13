import { interpolate, type ConnectionFacts } from "@/api/dataSource";
import { isVisible } from "../form/condition";
import { requestValues } from "../form/defaults";
import { isDangerous } from "./actionRules";
import {
  ActionEffectType,
  OpenTarget,
  RiskLevel,
  type Action,
  type ResourceIdentity,
  type Row,
} from "@/types/projection";

export interface ActionTarget {
  resource: ResourceIdentity | null;
  record: Row | null;
  // panel is the resource the hosting panel shows (${panel.*}).
  panel?: ResourceIdentity | null;
}

// ConfirmContext is what a confirm dialog knows beyond its targets: the
// values typed into the action's form and the connection.
export interface ConfirmContext {
  input?: Record<string, unknown> | null;
  connection?: ConnectionFacts | null;
}

const NO_TARGET: ActionTarget = { resource: null, record: null };

// recordIdentity prefers fields that stay the same while a live record's other
// values change, so re-opening an action reuses its dock tab.
export function recordIdentity(record: Row): string | null {
  if (record.ref?.uid) return record.ref.uid;
  if (record._key) return JSON.stringify(record._key);
  for (const key of ["id", "uid", "_id", "name", "key"]) {
    const v = record[key];
    if (typeof v === "string" || typeof v === "number") return String(v);
  }
  return null;
}

// targetKey identifies what a call acts on, so a selection that holds the
// same object twice (one row per waiter on a lock) runs it once.
function targetKey(target: ActionTarget): string {
  if (target.resource?.uid) return `uid:${target.resource.uid}`;
  const identity = target.record ? recordIdentity(target.record) : null;
  if (identity) return `id:${identity}`;
  return `row:${JSON.stringify(target.record ?? target.resource)}`;
}

export function uniqueTargets(targets: ActionTarget[]): ActionTarget[] {
  const seen = new Set<string>();
  return targets.filter((t) => {
    const key = targetKey(t);
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
}

function fill(
  template: string | undefined,
  target: ActionTarget,
  ctx: ConfirmContext = {},
): string {
  if (!template) return "";
  try {
    return interpolate(template, { ...target, ...ctx });
  } catch {
    return "";
  }
}

function fallbackName(target: ActionTarget): string {
  return (
    target.resource?.name ||
    target.record?.ref?.name ||
    (target.record ? recordIdentity(target.record) : null) ||
    ""
  );
}

export function targetLabel(
  action: Action,
  target: ActionTarget,
  ctx: ConfirmContext = {},
): string {
  return fill(action.target, target, ctx) || fallbackName(target);
}

// isCritical applies the route's criticality to this request: always, or when
// the values the handler will read match criticalWhen.
export function isCritical(
  action: Action,
  input?: Record<string, unknown> | null,
): boolean {
  if (action.critical) return true;
  return Boolean(
    action.criticalWhen &&
    isVisible(action.criticalWhen, requestValues(action.input, input)),
  );
}

function opensPanel(action: Action): boolean {
  return Boolean(
    action.panel &&
    (action.open === OpenTarget.Dock || action.open === OpenTarget.Dialog),
  );
}

// The route only returns text (a snippet) that is typed into a terminal the
// user is watching; nothing runs anywhere the user cannot see.
function typesIntoTerminal(action: Action): boolean {
  return Boolean(
    action.onSuccess?.effects?.some(
      (e) => e.type === ActionEffectType.TerminalInput,
    ),
  );
}

// Privileged mutations (kill a session, debug a pod, grant privileges) are as
// irreversible as a critical drop, so both ask the user to type the target.
// Privileged panels and downloads only open something; their confirm suffices.
// The SDK's NeedsTypedConfirm mirrors this, pinned by the shared cases in
// sdk/plugin/testdata/typed_confirm_cases.json.
export function needsTypedConfirm(
  action: Action,
  input?: Record<string, unknown> | null,
): boolean {
  if (isCritical(action, input)) return true;
  return (
    action.risk === RiskLevel.Privileged &&
    !opensPanel(action) &&
    action.open !== OpenTarget.Url &&
    !typesIntoTerminal(action)
  );
}

// confirmPhrase is what the user types: the count for a bulk action, else the
// declared phrase (a literal works with no target at all), else the target's
// name, else, for a critical action, its label.
export function confirmPhrase(
  action: Action,
  targets: ActionTarget[],
  ctx: ConfirmContext = {},
): string {
  if (!needsTypedConfirm(action, ctx.input)) return "";
  if (targets.length > 1) return String(targets.length);
  const target = targets[0];
  const phrase =
    fill(action.confirmPhrase, target ?? NO_TARGET, ctx) ||
    (target ? fallbackName(target) : "");
  if (phrase) return phrase;
  return isCritical(action, ctx.input) ? action.label : "";
}

export function confirmHeader(
  action: Action,
  targets: ActionTarget[],
  ctx: ConfirmContext = {},
): string {
  if (targets.length > 1) return `${action.label}: ${targets.length} items`;
  const target = targets[0] ?? NO_TARGET;
  // A toolbar's resource is the list's parent, so only a dangerous action is
  // titled with it by default; a declared target always names the row.
  const named =
    fill(action.target, target, ctx) ||
    (isDangerous(action) ? target.resource?.name : "") ||
    "";
  return named ? `${action.label} ${named}` : action.label;
}

export function confirmMessage(
  action: Action,
  targets: ActionTarget[],
  ctx: ConfirmContext = {},
): string {
  const templated = action.confirmText?.includes("${");
  if (action.confirmText && !templated) return action.confirmText;
  if (targets.length > 1) {
    return `Run "${action.label}" on ${targets.length} selected items?`;
  }
  const target = targets[0];
  if (action.confirmText) {
    const text = fill(action.confirmText, target ?? NO_TARGET, ctx);
    if (text) return text;
  }
  if (action.input && !action.confirmText) return "";
  const name =
    (target ? targetLabel(action, target, ctx) : "") ||
    ctx.connection?.name ||
    "";
  return name ? `Run "${action.label}" on ${name}?` : `Run "${action.label}"?`;
}
