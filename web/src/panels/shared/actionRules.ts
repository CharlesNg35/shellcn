import {
  RiskLevel,
  type Action,
  type Condition,
  type Row,
} from "@/types/projection";
import { isVisible, resolveField } from "../form/condition";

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

export function needsConfirmation(action: Action): boolean {
  return (
    action.requiresConfirm ||
    Boolean(action.critical) ||
    action.risk === RiskLevel.Destructive ||
    action.risk === RiskLevel.Privileged
  );
}

type ButtonSeverity = "secondary" | "danger" | "warn" | undefined;

// riskButton maps a route's risk to the preset's button tone: read-only actions
// stay quiet, writes are primary, destructive is danger, privileged is warn.
export function riskButton(risk: RiskLevel): {
  severity: ButtonSeverity;
  variant: "outlined" | undefined;
} {
  switch (risk) {
    case RiskLevel.Safe:
      return { severity: "secondary", variant: "outlined" };
    case RiskLevel.Destructive:
      return { severity: "danger", variant: undefined };
    case RiskLevel.Privileged:
      return { severity: "warn", variant: undefined };
    default:
      return { severity: undefined, variant: undefined };
  }
}

export function riskMenuClass(risk: RiskLevel): string {
  if (risk === RiskLevel.Destructive) return "text-rose-600 dark:text-rose-400";
  if (risk === RiskLevel.Privileged)
    return "text-amber-700 dark:text-amber-300";
  return "text-surface-700 dark:text-surface-200";
}
