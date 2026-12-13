import { describe, expect, it } from "vitest";
import type { Action } from "@/types/projection";
import { needsTypedConfirm } from "./actionTarget";
import raw from "../../../../sdk/plugin/testdata/typed_confirm_cases.json?raw";

interface Case {
  name: string;
  action: Partial<Action>;
  input?: Record<string, unknown>;
  typed: boolean;
}

const cases = JSON.parse(raw) as Case[];

describe("typed confirmation shared cases", () => {
  it.each(cases.map((c) => [c.name, c] as const))("%s", (_, c) => {
    const action = {
      id: "a",
      label: "A",
      routeId: "r",
      requiresConfirm: true,
      ...c.action,
    } as Action;
    expect(needsTypedConfirm(action, c.input)).toBe(c.typed);
  });
});
