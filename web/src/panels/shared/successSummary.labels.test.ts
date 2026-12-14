import { describe, expect, it } from "vitest";
import { RiskLevel, type Action } from "@/types/projection";
import { successSummary, type ActionTarget } from "./actionTarget";
import actions from "./testdata/first-party-actions.json";

const target: ActionTarget = {
  resource: { kind: "item", name: "web-1", uid: "u1" },
  record: { name: "web-1", id: "1", target: "localhost:8080" },
};

// Every first-party action's success toast (an action that opens a URL or a
// panel shows none), reviewed: a new or renamed action
// changes the snapshot, so its wording is read before it ships.
describe("success toast wording of every first-party action", () => {
  it("matches the reviewed snapshot", async () => {
    const lines = actions.map((a) => {
      const opens =
        a.open === "url" ||
        (a.panel && (a.open === "dock" || a.open === "dialog"));
      if (opens) return `${a.plugin} ${a.id} [${a.label}]: opens a ${a.open}`;
      const action = {
        routeId: a.id,
        method: "POST",
        risk: RiskLevel.Write,
        requiresConfirm: false,
        ...a,
      } as unknown as Action;
      const one = successSummary(action, [target], {
        input: { name: "new-1" },
      });
      const many = a.bulk
        ? ` | ${successSummary(action, [target, { ...target, resource: null, record: { name: "web-2" } }])}`
        : "";
      return `${a.plugin} ${a.id} [${a.label}]: ${one}${many}`;
    });
    await expect(lines.join("\n") + "\n").toMatchFileSnapshot(
      "./__snapshots__/successSummary.labels.txt",
    );
  });
});
