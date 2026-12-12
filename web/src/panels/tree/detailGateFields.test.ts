import { describe, expect, it } from "vitest";
import { detailGateFields } from "./detailGateFields";
import type { Action, ResourceType } from "@/types/projection";

const resource = {
  kind: "container",
  title: "Containers",
  list: { routeId: "docker.containers.list" },
  columns: [],
  actions: { detail: ["start", "exec"] },
  detail: {
    header: { statusField: "state" },
    tabs: [
      {
        key: "stats",
        label: "Stats",
        panel: "metrics",
        visibleWhen: {
          allOf: [{ field: "state", op: "eq", value: "running" }],
        },
      },
      {
        key: "shell",
        label: "Shell",
        panel: "terminal",
        variants: [
          {
            panel: "terminal_grid",
            visibleWhen: {
              any: [{ anyOf: [{ field: "health.status", op: "eq" }] }],
            },
          },
        ],
      },
    ],
  },
} as unknown as ResourceType;

const actions = [
  {
    id: "start",
    enabledWhen: { not: { allOf: [{ field: "paused", op: "eq" }] } },
  },
  { id: "exec", visibleWhen: { allOf: [{ field: "tty", op: "eq" }] } },
  { id: "list-only", enabledWhen: { allOf: [{ field: "command", op: "eq" }] } },
] as unknown as Action[];

describe("detailGateFields", () => {
  it("collects the status field and every field a detail condition reads", () => {
    expect(detailGateFields(resource, actions)).toEqual([
      "health",
      "paused",
      "state",
      "tty",
    ]);
  });
});
