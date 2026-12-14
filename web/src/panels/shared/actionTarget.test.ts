import { describe, expect, it } from "vitest";
import { RiskLevel, type Action } from "@/types/projection";
import {
  actionVerb,
  selectionTitle,
  confirmHeader,
  confirmConsequence,
  confirmMessage,
  confirmPhrase,
  isCritical,
  successSummary,
  targetLabel,
  uniqueTargets,
  type ActionTarget,
} from "./actionTarget";

const terminate: Action = {
  id: "pg.session.terminate",
  label: "Terminate session",
  routeId: "pg.session.terminate",
  risk: RiskLevel.Privileged,
  requiresConfirm: true,
  target: "${record.pid} (${record.usename})",
  confirmPhrase: "${record.pid}",
  confirmText: "End backend ${record.pid}? Its open transaction rolls back.",
};

function session(pid: number, usename: string): ActionTarget {
  return { resource: null, record: { pid, usename } };
}

describe("action targets", () => {
  it("runs a target selected twice only once", () => {
    const targets = [
      session(7, "a"),
      { resource: null, record: { pid: 9, usename: "b", _key: { pid: 9 } } },
      { resource: null, record: { pid: 9, usename: "b", _key: { pid: 9 } } },
      { resource: { kind: "pod", name: "x", uid: "u1" }, record: null },
      { resource: { kind: "pod", name: "x", uid: "u1" }, record: null },
    ];
    expect(uniqueTargets(targets)).toHaveLength(3);
  });

  it("asks no question of a create form that has no row yet", () => {
    const create = {
      id: "tunnel.create",
      label: "New tunnel",
      routeId: "tunnel.create",
      risk: RiskLevel.Write,
      requiresConfirm: true,
      noun: { one: "tunnel", other: "tunnels" },
      target: "${input.name}",
      input: { groups: [] },
    } as unknown as Action;
    const none: ActionTarget = { resource: null, record: null };
    expect(confirmMessage(create, [none])).toBe("");
    expect(confirmMessage(create, [none], { input: { name: "web" } })).toBe(
      "New tunnel web?",
    );
    const prune = {
      ...create,
      input: undefined,
      label: "Prune unused",
      verb: "Remove",
      target: undefined,
    };
    expect(confirmMessage(prune, [none])).toBe("Prune unused?");
    expect(successSummary(prune, [none])).toBe("Prune unused: tunnels removed");
  });

  it("words an action it cannot conjugate as done, never as succeeded", () => {
    const rollback = {
      id: "rollout.rollback",
      label: "Roll back to this revision",
      routeId: "rollout.rollback",
      risk: RiskLevel.Write,
      requiresConfirm: false,
      noun: { one: "project", other: "projects" },
      verb: "Stop and force remove the containers of",
    } as unknown as Action;
    const row: ActionTarget = { resource: null, record: { name: "a" } };
    expect(
      successSummary({ ...rollback, noun: undefined, verb: undefined }, [row]),
    ).toBe("Roll back to this revision: done");
    expect(
      successSummary({ ...rollback, bulk: true, target: "${record.name}" }, [
        row,
        { resource: null, record: { name: "b" } },
      ]),
    ).toBe("Roll back to this revision: done for 2 projects");
  });

  it("names a row from the manifest's target template", () => {
    expect(targetLabel(terminate, session(1234, "alice"))).toBe("1234 (alice)");
  });

  it("falls back to the resource name, then a record identity", () => {
    const plain: Action = { ...terminate, target: undefined };
    expect(
      targetLabel(plain, {
        resource: { kind: "db", name: "sales", uid: "u" },
        record: null,
      }),
    ).toBe("sales");
    expect(targetLabel(plain, { resource: null, record: { id: 7 } })).toBe("7");
    expect(targetLabel(plain, { resource: null, record: { pid: 1 } })).toBe("");
  });

  it("titles a restore by the guest its VMID would replace", () => {
    const restore: Action = {
      id: "restore",
      label: "Restore",
      routeId: "restore",
      risk: RiskLevel.Destructive,
      requiresConfirm: true,
      target: "${option.vmid}",
      confirmPhrase: "${input.vmid}",
    };
    const backup = {
      resource: { kind: "storage", name: "local", uid: "b" },
      record: null,
    };
    expect(
      confirmHeader(restore, [backup], {
        input: { vmid: "100" },
        option: { vmid: "VM 100 (web)" },
      }),
    ).toBe("Restore VM 100 (web)");
    expect(
      confirmHeader(restore, [backup], { input: { vmid: "300" }, option: {} }),
    ).toBe("Restore 300");
  });

  it("adds a confirm note only while its input condition holds", () => {
    const restore: Action = {
      id: "restore",
      label: "Restore",
      routeId: "restore",
      risk: RiskLevel.Destructive,
      requiresConfirm: true,
      confirmText: "Restore this backup archive into ${option.vmid}.",
      confirmNotes: [
        {
          when: { allOf: [{ field: "force", op: "eq", value: true }] },
          text: "${option.vmid} and its current disks are replaced.",
        },
      ],
      input: {
        groups: [
          {
            name: "Restore",
            fields: [
              { key: "vmid", label: "VMID", type: "text" },
              { key: "force", label: "Overwrite", type: "toggle" },
            ],
          },
        ],
      },
    };
    const option = { vmid: "VM 100 (web)" };
    const off = { input: { vmid: "100" }, option };
    const on = { input: { vmid: "100", force: true }, option };
    expect(confirmMessage(restore, [], off)).toBe(
      "Restore this backup archive into VM 100 (web).",
    );
    expect(confirmConsequence(restore, [], off)).toBe("");
    expect(confirmMessage(restore, [], on)).toBe(
      "Restore this backup archive into VM 100 (web).",
    );
    expect(confirmConsequence(restore, [], on)).toBe(
      "VM 100 (web) and its current disks are replaced.",
    );
  });

  it("keeps a target readable when its template cannot resolve", () => {
    expect(
      targetLabel(terminate, {
        resource: { kind: "session", name: "s-1", uid: "u" },
        record: { pid: 9 },
      }),
    ).toBe("s-1");
  });

  it("titles a single-target dialog with the action and its target", () => {
    expect(confirmHeader(terminate, [session(1234, "alice")])).toBe(
      "Terminate session 1234 (alice)",
    );
    expect(confirmHeader(terminate, [session(1, "a"), session(2, "b")])).toBe(
      "Terminate session (2 items)",
    );
  });

  it("names a selection with the action's declared noun", () => {
    const noun = { one: "session", other: "sessions" };
    const named: Action = {
      ...terminate,
      noun,
      confirmText: "Clients are disconnected.",
    };
    const two = [session(1, "a"), session(2, "b")];
    expect(actionVerb(named)).toBe("Terminate");
    expect(selectionTitle(named, 3)).toBe("Terminate 3 sessions");
    expect(confirmHeader(named, two)).toBe("Terminate 2 sessions");
    expect(confirmHeader(named, [session(7, "a")])).toBe(
      "Terminate session 7 (a)",
    );
    expect(confirmMessage(named, two)).toBe(
      "Terminate 2 sessions? Clients are disconnected.",
    );
    expect(confirmMessage(named, [session(7, "a")])).toBe(
      "Terminate session 7 (a)? Clients are disconnected.",
    );
    const singular: Action = {
      ...named,
      confirmTextOne: "The client is disconnected.",
    };
    expect(confirmMessage(singular, [session(7, "a")])).toBe(
      "Terminate session 7 (a)? The client is disconnected.",
    );
    expect(confirmMessage(singular, two)).toBe(
      "Terminate 2 sessions? Clients are disconnected.",
    );
    const cancel: Action = {
      ...named,
      label: "Cancel query",
      verb: "Cancel the running query of",
    };
    expect(selectionTitle(cancel, 1)).toBe(
      "Cancel the running query of 1 session",
    );
    expect(confirmHeader(cancel, [session(7, "a")])).toBe("Cancel query 7 (a)");
    expect(
      confirmHeader({ ...named, label: "Remove", target: undefined }, [
        { resource: { kind: "c", name: "web-1", uid: "u" }, record: null },
      ]),
    ).toBe("Remove session web-1");
    const remove: Action = {
      ...named,
      label: "Remove",
      target: undefined,
      confirmText: undefined,
      noun: { one: "container", other: "containers" },
    };
    expect(
      confirmMessage(remove, [
        { resource: { kind: "c", name: "web-1", uid: "u" }, record: null },
      ]),
    ).toBe("Remove container web-1?");
  });

  it("titles a dangerous action with its resource, but not a toolbar write", () => {
    const resource = { kind: "pod", name: "web-1", uid: "u" };
    const remove: Action = {
      id: "rm",
      label: "Delete",
      routeId: "x.rm",
      risk: RiskLevel.Destructive,
      requiresConfirm: true,
    };
    expect(confirmHeader(remove, [{ resource, record: null }])).toBe(
      "Delete web-1",
    );
    expect(
      confirmHeader({ ...remove, risk: RiskLevel.Write }, [
        { resource, record: null },
      ]),
    ).toBe("Delete");
  });

  it("interpolates confirm text for one target and lists targets for many", () => {
    expect(confirmMessage(terminate, [session(1234, "alice")])).toBe(
      "End backend 1234? Its open transaction rolls back.",
    );
    expect(confirmMessage(terminate, [session(1, "a"), session(2, "b")])).toBe(
      'Run "Terminate session" on 2 items?',
    );
  });

  it("asks privileged mutations to type the target", () => {
    expect(confirmPhrase(terminate, [session(1234, "alice")])).toBe("1234");
    expect(
      confirmPhrase({ ...terminate, confirmPhrase: undefined }, [
        { resource: { kind: "pod", name: "web-1", uid: "u" }, record: null },
      ]),
    ).toBe("web-1");
    expect(confirmPhrase(terminate, [session(1, "a"), session(2, "b")])).toBe(
      "2",
    );
  });

  it("does not ask to type for privileged panels or untargeted actions", () => {
    const shell: Action = {
      ...terminate,
      confirmPhrase: undefined,
      open: "dock",
      panel: "terminal",
    };
    expect(
      confirmPhrase(shell, [
        { resource: { kind: "pod", name: "web-1", uid: "u" }, record: null },
      ]),
    ).toBe("");
    const createUser: Action = {
      ...terminate,
      confirmPhrase: undefined,
      target: undefined,
    };
    expect(confirmPhrase(createUser, [])).toBe("");
    const snippet: Action = {
      ...terminate,
      confirmPhrase: undefined,
      onSuccess: { effects: [{ type: "terminal_input" }] },
    };
    expect(
      confirmPhrase(snippet, [
        {
          resource: { kind: "snippet", name: "disk usage", uid: "s" },
          record: null,
        },
      ]),
    ).toBe("");
  });

  it("keeps a critical action's typed name even without a target", () => {
    const prune: Action = {
      id: "prune",
      label: "Prune unused",
      routeId: "x.prune",
      risk: RiskLevel.Destructive,
      critical: true,
      requiresConfirm: true,
    };
    expect(confirmPhrase(prune, [])).toBe("Prune unused");
  });

  it("leaves a destructive non-critical action without typing", () => {
    const remove: Action = {
      id: "rm",
      label: "Remove",
      routeId: "x.rm",
      risk: RiskLevel.Destructive,
      requiresConfirm: true,
    };
    expect(
      confirmPhrase(remove, [
        { resource: { kind: "c", name: "web", uid: "u" }, record: null },
      ]),
    ).toBe("");
  });
});

describe("confirm templates beyond the row", () => {
  const flush: Action = {
    id: "flush",
    label: "Flush all",
    routeId: "x.flush",
    risk: RiskLevel.Destructive,
    critical: true,
    requiresConfirm: true,
    confirmPhrase: "flush_all",
  };

  it("asks for a literal phrase on a toolbar action with no target", () => {
    expect(confirmPhrase(flush, [])).toBe("flush_all");
  });

  it("asks for the connection name on a connection-wide action", () => {
    const action = { ...flush, confirmPhrase: "${connection.name}" };
    expect(
      confirmPhrase(action, [], {
        connection: { id: "c1", name: "prod-cache", protocol: "acme" },
      }),
    ).toBe("prod-cache");
  });

  it("asks the user to retype what they entered in the form", () => {
    const action: Action = {
      ...flush,
      confirmPhrase: "${input.selector}",
      confirmText: "Delete every series matching ${input.selector}?",
    };
    const ctx = { input: { selector: 'up{job="api"}' } };
    expect(confirmPhrase(action, [], ctx)).toBe('up{job="api"}');
    expect(confirmMessage(action, [], ctx)).toBe(
      'Delete every series matching up{job="api"}?',
    );
  });

  it("names the connection when a templated text cannot resolve", () => {
    const action: Action = {
      ...flush,
      confirmText: "Delete ${input.ids} from ${connection.name}?",
    };
    const connection = { id: "c1", name: "prod-cache", protocol: "acme" };
    expect(confirmMessage(action, [], { input: {}, connection })).toBe(
      'Run "Flush all" on prod-cache?',
    );
  });

  it("names the panel's resource from a row action", () => {
    const action: Action = {
      ...flush,
      target: "${record.name} in ${panel.name}",
      confirmPhrase: "${record.name}",
    };
    const row: ActionTarget = {
      resource: null,
      record: { name: "idx_users" },
      panel: { kind: "table", name: "users", uid: "t1" },
    };
    expect(targetLabel(action, row)).toBe("idx_users in users");
  });

  it("is critical only for the input criticalWhen matches", () => {
    const purge: Action = {
      id: "purge",
      label: "Delete vectors",
      routeId: "x.purge",
      risk: RiskLevel.Destructive,
      requiresConfirm: true,
      criticalWhen: { allOf: [{ field: "all", op: "eq", value: true }] },
    };
    const index = {
      resource: { kind: "index", name: "docs", uid: "i" },
      record: null,
    };
    expect(isCritical(purge, { all: false, ids: ["a"] })).toBe(false);
    expect(confirmPhrase(purge, [index], { input: { ids: ["a"] } })).toBe("");
    expect(isCritical(purge, { all: true })).toBe(true);
    expect(confirmPhrase(purge, [index], { input: { all: true } })).toBe(
      "docs",
    );
  });
});

describe("success summaries", () => {
  const tunnel = { one: "tunnel", other: "tunnels" };
  const act = (a: Partial<Action> & Pick<Action, "id" | "label">): Action => ({
    routeId: a.id,
    risk: RiskLevel.Write,
    requiresConfirm: false,
    ...a,
  });
  const row = (name: string): ActionTarget => ({
    resource: null,
    record: { name },
  });

  it("names the created thing from the form", () => {
    const create = act({
      id: "t.create",
      label: "New tunnel",
      routeId: "t.create",
      noun: tunnel,
      target: "${input.name}",
    });
    expect(
      successSummary(create, [{ resource: null, record: null }], {
        input: { name: "Loopback app" },
      }),
    ).toBe('Tunnel "Loopback app" created');
  });

  it("counts a selection with the noun", () => {
    const remove = act({
      id: "t.delete",
      label: "Delete",
      routeId: "t.delete",
      risk: RiskLevel.Destructive,
      noun: tunnel,
      target: "${record.name}",
    });
    expect(successSummary(remove, [row("a")])).toBe('Tunnel "a" deleted');
    expect(successSummary(remove, [row("a"), row("b")])).toBe(
      "2 tunnels deleted",
    );
  });

  it("reads the thing from a '<verb> <thing>' label without a noun", () => {
    const create = act({
      id: "pg.table.create",
      label: "Create table",
      routeId: "pg.table.create",
    });
    expect(successSummary(create, [row("x")])).toBe("Table created");
  });

  it("names the resource a bare verb acted on", () => {
    const pause = act({
      id: "docker.container.pause",
      label: "Pause",
      routeId: "docker.container.pause",
    });
    const web = { kind: "container", name: "web-1", uid: "c1" };
    expect(successSummary(pause, [{ resource: web, record: null }])).toBe(
      '"web-1" paused',
    );
  });

  it("falls back to '<label>: done' for a verb it cannot inflect", () => {
    const inspect = act({
      id: "x.inspect",
      label: "Inspect",
      routeId: "x.inspect",
    });
    expect(successSummary(inspect, [row("x")])).toBe("Inspect: done");
    expect(successSummary(terminate, [session(7, "a")])).toBe(
      'Session "7 (a)" terminated',
    );
  });

  it("never reads an adverb or a second verb as the thing acted on", () => {
    for (const label of ["Trigger now", "Backup now", "Rename or move"]) {
      const a = act({ id: label, label, routeId: label });
      expect(successSummary(a, [row("x")])).toBe(`${label}: done`);
    }
    const rollBack = act({
      id: "k8s.rollback",
      label: "Roll back to this revision",
      routeId: "k8s.rollback",
    });
    expect(successSummary(rollBack, [row("x")])).toBe(
      "Roll back to this revision: done",
    );
    const multiWord = act({ id: "r", label: "Roll back", routeId: "r" });
    expect(
      successSummary(multiWord, [
        { resource: { kind: "vm", name: "vm-1", uid: "1" }, record: null },
      ]),
    ).toBe('"vm-1" rolled back');
  });

  it("uses the declared success text, interpolated for one target", () => {
    const trigger = act({
      id: "k8s.cronjob.trigger",
      label: "Trigger now",
      routeId: "k8s.cronjob.trigger",
      successText: "Job started from ${record.name}",
    });
    expect(successSummary(trigger, [row("nightly")])).toBe(
      "Job started from nightly",
    );
    expect(successSummary(trigger, [row("a"), row("b")])).toBe(
      "Trigger now: done for 2 items",
    );
  });
});
