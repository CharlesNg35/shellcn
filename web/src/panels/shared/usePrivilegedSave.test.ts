import { beforeEach, describe, expect, it } from "vitest";
import { createPinia, setActivePinia } from "pinia";
import { useConnectionsStore } from "@/stores/connections";
import { RiskLevel, type PluginProjection } from "@/types/projection";
import { usePrivilegedSave } from "./usePrivilegedSave";

function setup(resourceName = "") {
  const store = useConnectionsStore();
  store.connections = [
    {
      id: "c1",
      name: "prod-db",
      protocol: "acme",
      transport: "direct",
    } as never,
  ];
  store.projections = {
    acme: { privilegedRoutes: ["acme.config.save"] } as PluginProjection,
  };
  return usePrivilegedSave({
    connectionId: () => "c1",
    resource: () =>
      resourceName
        ? { kind: "db", name: resourceName, uid: resourceName }
        : null,
    label: () => "Apply",
  });
}

describe("usePrivilegedSave", () => {
  beforeEach(() => setActivePinia(createPinia()));

  it("lets a save through a route that is not privileged", async () => {
    const save = setup();
    await expect(save.confirm("acme.notes.save")).resolves.toBe(true);
    expect(save.action.value).toBeNull();
  });

  it("asks to type the resource name before a privileged save", async () => {
    const save = setup("orders");
    const answer = save.confirm("acme.config.save");
    expect(save.action.value).toMatchObject({
      label: "Apply",
      risk: RiskLevel.Privileged,
    });
    expect(save.view.value).toMatchObject({
      header: "Apply orders",
      phrase: "orders",
      tone: "danger",
    });
    save.accept();
    await expect(answer).resolves.toBe(true);
    expect(save.action.value).toBeNull();
  });

  it("falls back to the connection name and can be cancelled", async () => {
    const save = setup();
    const answer = save.confirm("acme.config.save");
    expect(save.view.value?.phrase).toBe("prod-db");
    save.cancel();
    await expect(answer).resolves.toBe(false);
  });

  it("drops an earlier pending save when another starts", async () => {
    const save = setup();
    const first = save.confirm("acme.config.save");
    const second = save.confirm("acme.config.save");
    await expect(first).resolves.toBe(false);
    save.accept();
    await expect(second).resolves.toBe(true);
  });
});
