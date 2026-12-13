import { describe, expect, it } from "vitest";
import { RiskLevel, type Action } from "@/types/projection";
import { actionTone, confirmTone, primaryActionId } from "./actionRules";

function act(id: string, risk: RiskLevel, extra: Partial<Action> = {}): Action {
  return { id, label: id, routeId: id, risk, requiresConfirm: false, ...extra };
}

describe("action hierarchy", () => {
  it("keeps every header action quiet unless it is the bar's primary", () => {
    expect(actionTone(act("a", RiskLevel.Safe))).toEqual({
      severity: "secondary",
      variant: "outlined",
    });
    expect(actionTone(act("a", RiskLevel.Write))).toEqual({
      severity: "secondary",
      variant: "outlined",
    });
    expect(actionTone(act("a", RiskLevel.Write), true)).toEqual({
      severity: undefined,
      variant: undefined,
    });
  });

  it("outlines destructive and privileged actions in their risk colour", () => {
    expect(actionTone(act("a", RiskLevel.Destructive))).toEqual({
      severity: "danger",
      variant: "outlined",
    });
    expect(actionTone(act("a", RiskLevel.Privileged))).toEqual({
      severity: "warn",
      variant: "outlined",
    });
  });

  it("promotes only the first ungrouped write action", () => {
    const actions = [
      act("prune", RiskLevel.Destructive),
      act("grouped", RiskLevel.Write, { group: "More" }),
      act("pull", RiskLevel.Write),
      act("build", RiskLevel.Write),
    ];
    expect(primaryActionId(actions)).toBe("pull");
    expect(primaryActionId([act("x", RiskLevel.Safe)])).toBeNull();
  });

  it("confirms destructive, critical and targeted privileged actions in danger", () => {
    expect(confirmTone(act("a", RiskLevel.Privileged), "web-1")).toBe("danger");
    expect(confirmTone(act("a", RiskLevel.Privileged))).toBe("warn");
    expect(confirmTone(act("a", RiskLevel.Destructive))).toBe("danger");
    expect(confirmTone(act("a", RiskLevel.Write, { critical: true }))).toBe(
      "danger",
    );
    expect(confirmTone(act("a", RiskLevel.Write))).toBeUndefined();
  });
});
