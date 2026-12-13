import {
  RiskLevel,
  type Action,
  type Condition,
  type Row,
} from "@/types/projection";
import { isVisible, resolveField } from "../form/condition";

// actionsByIds picks the declared actions a resource lists by id, in order,
// skipping ids the manifest does not declare.
export function actionsByIds(
  actions: readonly Action[] | undefined,
  ids: readonly string[],
): Action[] {
  return ids
    .map((id) => actions?.find((a) => a.id === id))
    .filter((a): a is Action => Boolean(a));
}

// recordMatches evaluates an action rule against a row. A rule over a field the
// row does not carry is treated as satisfied, so partial rows (e.g. tree nodes)
// keep their actions; empty/notEmpty still see the missing value.
export function recordMatches(cond: Condition, rec: Row): boolean {
  const r = rec as Record<string, unknown>;
  const rules = [...(cond.allOf ?? []), ...(cond.anyOf ?? [])];
  if (
    rules.some(
      (x) =>
        resolveField(r, x.field) === undefined &&
        x.op !== "empty" &&
        x.op !== "notEmpty",
    )
  ) {
    return true;
  }
  return isVisible(cond, r);
}

export function isActionEnabled(action: Action, records: Row[]): boolean {
  const cond = action.enabledWhen;
  if (!cond) return true;
  return records.every((rec) => recordMatches(cond, rec));
}

export function isActionShown(
  action: Action,
  targetCount: number,
  records: Row[],
): boolean {
  if (targetCount > 1 && !action.bulk) return false;
  const cond = action.visibleWhen;
  if (!cond || records.length === 0) return true;
  return records.every((rec) => recordMatches(cond, rec));
}

export function isDangerous(action: Action): boolean {
  return (
    Boolean(action.critical) ||
    action.risk === RiskLevel.Destructive ||
    action.risk === RiskLevel.Privileged
  );
}

export function needsConfirmation(action: Action): boolean {
  return action.requiresConfirm || isDangerous(action);
}

type ButtonSeverity = "secondary" | "danger" | "warn" | undefined;

export interface ButtonTone {
  severity: ButtonSeverity;
  variant: "outlined" | undefined;
}

// actionTone keeps an action bar to one solid button, the bar's primary write
// action. Everything else is outlined and tinted by risk, so destructive and
// privileged actions stand out without competing with the primary.
export function actionTone(action: Action, primary = false): ButtonTone {
  switch (action.risk) {
    case RiskLevel.Destructive:
      return { severity: "danger", variant: "outlined" };
    case RiskLevel.Privileged:
      return { severity: "warn", variant: "outlined" };
    case RiskLevel.Write:
      if (primary) return { severity: undefined, variant: undefined };
      return { severity: "secondary", variant: "outlined" };
    default:
      return { severity: "secondary", variant: "outlined" };
  }
}

export function primaryActionId(actions: Action[]): string | null {
  return (
    actions.find((a) => !a.group && a.risk === RiskLevel.Write)?.id ?? null
  );
}

// A privileged action aimed at a named target (kill, debug, grant) is as final
// as a delete; one without a target (create a user) is elevated but
// constructive, so it confirms in warn.
export function confirmTone(
  action: Action,
  typedPhrase = "",
): "danger" | "warn" | undefined {
  if (action.critical || action.risk === RiskLevel.Destructive) return "danger";
  if (action.risk === RiskLevel.Privileged)
    return typedPhrase ? "danger" : "warn";
  return undefined;
}

export function riskMenuClass(risk: RiskLevel): string {
  if (risk === RiskLevel.Destructive) return "text-rose-600 dark:text-rose-400";
  if (risk === RiskLevel.Privileged)
    return "text-amber-700 dark:text-amber-300";
  return "text-surface-700 dark:text-surface-200";
}
