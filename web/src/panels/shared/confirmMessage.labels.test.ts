import { describe, expect, it } from "vitest";
import { RiskLevel, type Action } from "@/types/projection";
import { confirmMessage, type ActionTarget } from "./actionTarget";
import actions from "./testdata/first-party-actions.json";

const row: ActionTarget = {
  resource: { kind: "item", name: "web-1", uid: "u1" },
  record: { name: "web-1", id: "1", target: "localhost:8080" },
};
const toolbar: ActionTarget = { resource: null, record: null };

// Every first-party action's confirm question, on its row or from a toolbar,
// and on two rows when it runs in bulk, reviewed like the success toasts.
describe("confirm wording of every first-party action", () => {
  it("matches the reviewed snapshot", async () => {
    const lines = actions.map((a) => {
      const action = {
        routeId: a.id,
        method: "POST",
        risk: RiskLevel.Write,
        requiresConfirm: true,
        ...a,
        input: a.hasInput ? { groups: [] } : undefined,
      } as unknown as Action;
      // A create form or an action on a set runs from a toolbar, with no row.
      const onSet = !a.target && !a.bulk;
      const parts = [confirmMessage(action, [onSet ? toolbar : row])];
      if (a.bulk)
        parts.push(
          confirmMessage(action, [
            row,
            { ...row, resource: null, record: { name: "web-2" } },
          ]),
        );
      return `${a.plugin} ${a.id} [${a.label}]: ${parts.map((p) => p || "-").join(" | ")}`;
    });
    await expect(lines.join("\n") + "\n").toMatchFileSnapshot(
      "./__snapshots__/confirmMessage.labels.txt",
    );
  });
});
