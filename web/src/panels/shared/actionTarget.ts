import { rowKey, rowRef } from "@/types/projection";
import { interpolate, type ConnectionFacts } from "@/api/dataSource";
import { isVisible } from "../form/condition";
import { requestValues } from "../form/defaults";
import { ITEM, countNoun } from "@/lib/plural";
import { pastParticiple } from "@/lib/verbs";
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
// values typed into the action's form, the labels of the options they match,
// and the connection.
export interface ConfirmContext {
  input?: Record<string, unknown> | null;
  option?: Record<string, string> | null;
  connection?: ConnectionFacts | null;
}

const NO_TARGET: ActionTarget = { resource: null, record: null };

// recordIdentity prefers fields that stay the same while a live record's other
// values change, so re-opening an action reuses its dock tab.
export function recordIdentity(record: Row): string | null {
  const ref = rowRef(record);
  if (ref?.uid) return ref.uid;
  const key = rowKey(record);
  if (key) return JSON.stringify(key);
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
    rowRef(target.record)?.name ||
    (target.record ? recordIdentity(target.record) : null) ||
    ""
  );
}

// identifiesTarget reports whether value is the target's own identity (its
// uid, name or key), so the target's name may describe that value.
export function identifiesTarget(target: ActionTarget, value: string): boolean {
  const ref = target.resource ?? rowRef(target.record);
  const ids = [
    ref?.uid,
    ref?.name,
    target.record ? recordIdentity(target.record) : null,
  ];
  return ids.some((id) => id != null && id !== "" && String(id) === value);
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

// actionVerb is the label's verb phrase: the declared verb, or the label
// without its trailing noun ("Terminate session" acting on sessions).
export function actionVerb(action: Action): string {
  if (action.verb) return action.verb;
  const one = action.noun?.one;
  const label = action.label;
  if (one && label.toLowerCase().endsWith(` ${one.toLowerCase()}`)) {
    return label.slice(0, -one.length - 1);
  }
  return label;
}

// selectionTitle names a bulk run: "Terminate 3 sessions", or without a
// declared noun "Remove (3 items)".
export function selectionTitle(action: Action, count: number): string {
  return action.noun
    ? `${actionVerb(action)} ${countNoun(count, action.noun)}`
    : `${action.label} (${countNoun(count)})`;
}

// A toolbar's resource is the list's parent, so only a dangerous action is
// titled with it by default; a declared target always names the row.
function namedTarget(
  action: Action,
  target: ActionTarget | undefined,
  ctx: ConfirmContext = {},
): string {
  if (!target) return "";
  return (
    fill(action.target, target, ctx) ||
    (isDangerous(action) ? target.resource?.name : "") ||
    ""
  );
}

export function confirmHeader(
  action: Action,
  targets: ActionTarget[],
  ctx: ConfirmContext = {},
): string {
  if (targets.length > 1) return selectionTitle(action, targets.length);
  const named = namedTarget(action, targets[0], ctx);
  if (!named) return action.label;
  // A bare-verb label ("Remove") gains its noun; a label that already names
  // the thing ("Cancel query") stays as the title.
  return action.noun && actionVerb(action) === action.label && !action.verb
    ? `${action.label} ${action.noun.one} ${named}`
    : `${action.label} ${named}`;
}

function capitalize(text: string): string {
  return text.charAt(0).toUpperCase() + text.slice(1);
}

// Words that make the rest of a label something other than the thing acted
// on: "Trigger now", "Rename or move", "Roll back to this revision".
const NOT_A_SUBJECT = new Set([
  "again",
  "all",
  "and",
  "as",
  "back",
  "down",
  "for",
  "from",
  "here",
  "in",
  "into",
  "now",
  "of",
  "off",
  "on",
  "onto",
  "or",
  "out",
  "over",
  "to",
  "up",
  "with",
]);

// verbAndSubject reads "<known verb> <noun phrase>" from a label ("Create
// table", "Roll back"); anything else has no outcome wording.
function verbAndSubject(
  text: string,
): { done: string; subject: string } | null {
  const words = text.trim().split(/\s+/);
  for (const n of [2, 1]) {
    if (words.length < n) continue;
    const done = pastParticiple(words.slice(0, n).join(" "));
    if (!done) continue;
    const rest = words.slice(n);
    if (rest.some((w) => NOT_A_SUBJECT.has(w.toLowerCase()))) return null;
    return { done, subject: rest.join(" ") };
  }
  return null;
}

// outcomeWords splits an action into the verb it performs and what it acts
// on: the declared noun with a verb that is exactly a known one, else a
// "<verb> <thing>" label.
function outcomeWords(
  action: Action,
): { done: string; subject: string } | null {
  if (action.noun) {
    const verb = verbAndSubject(actionVerb(action));
    return verb && !verb.subject
      ? { done: verb.done, subject: action.noun.one }
      : null;
  }
  return verbAndSubject(action.label);
}

// successSummary words a finished action as its outcome: 'Tunnel "web"
// created', "Table created", '"web-1" paused', "3 sessions terminated". A
// declared successText wins; a label that is not "<verb> <thing>" reads
// "<label>: done", or "<label>: done for 2 projects".
export function successSummary(
  action: Action,
  targets: ActionTarget[],
  ctx: ConfirmContext = {},
): string {
  const many = targets.length > 1;
  const fallback = many
    ? `${action.label}: done for ${countNoun(targets.length, action.noun ?? ITEM)}`
    : `${action.label}: done`;
  if (action.successText && !many) {
    const text = fill(action.successText, targets[0] ?? NO_TARGET, ctx);
    if (text) return text;
  }
  const outcome = outcomeWords(action);
  if (!outcome) return fallback;
  const { done, subject } = outcome;
  // An action on a set rather than a row ("Prune unused" removing images:
  // no target, no bulk) acts on any number of them; say what happened under
  // its name.
  if (action.noun && action.verb && !action.target && !action.bulk) {
    return `${action.label}: ${many ? countNoun(targets.length, action.noun) : action.noun.other} ${done}`;
  }
  if (many) {
    return action.noun
      ? `${capitalize(countNoun(targets.length, action.noun))} ${done}`
      : fallback;
  }
  const target = targets[0];
  const named =
    namedTarget(action, target, ctx) ||
    (!subject && target ? fallbackName(target) : "");
  const words = [subject, named && `"${named}"`].filter(Boolean).join(" ");
  return words ? `${capitalize(words)} ${done}` : fallback;
}

// With a declared noun the dialog asks the question and ConfirmText states
// the consequence, so one text serves one target and many.
function nounQuestion(
  action: Action,
  targets: ActionTarget[],
  ctx: ConfirmContext = {},
): string {
  const noun = action.noun!;
  if (targets.length > 1) return `${selectionTitle(action, targets.length)}?`;
  const target = targets[0];
  const name = target ? targetLabel(action, target, ctx) : "";
  if (name) return `${actionVerb(action)} ${noun.one} ${name}?`;
  // "this <noun>" only stands for a row the action was opened on; a toolbar
  // or create action has none, and its form says the rest.
  if (target?.record || target?.resource)
    return `${actionVerb(action)} this ${noun.one}?`;
  return action.input ? "" : `${action.label}?`;
}

// confirmConsequence is what the action's matching confirm notes say it
// destroys or changes, e.g. "VM 100 (web) and its current disks are replaced."
export function confirmConsequence(
  action: Action,
  targets: ActionTarget[],
  ctx: ConfirmContext = {},
): string {
  const values = requestValues(action.input, ctx.input);
  return (action.confirmNotes ?? [])
    .filter((n) => isVisible(n.when, values))
    .map((n) => fill(n.text, targets[0] ?? NO_TARGET, ctx))
    .filter(Boolean)
    .join(" ");
}

export function confirmMessage(
  action: Action,
  targets: ActionTarget[],
  ctx: ConfirmContext = {},
): string {
  if (action.noun) {
    const consequence =
      targets.length === 1 && targets[0]
        ? fill(action.confirmTextOne ?? action.confirmText, targets[0], ctx)
        : action.confirmText?.includes("${")
          ? ""
          : (action.confirmText ?? "");
    return [nounQuestion(action, targets, ctx), consequence]
      .filter(Boolean)
      .join(" ");
  }
  const templated = action.confirmText?.includes("${");
  if (action.confirmText && !templated) return action.confirmText;
  if (targets.length > 1) {
    return `Run "${action.label}" on ${countNoun(targets.length)}?`;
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
