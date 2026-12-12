import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import DockHeldNotice from "./DockHeldNotice.vue";
import type { DockItem } from "@/stores/dock";

const item = (extra: Partial<DockItem>): DockItem => ({
  id: "vm.console:101",
  title: "db01 · Root console",
  panel: "terminal",
  source: { routeId: "pve.vm.console", method: "WS" },
  resource: { kind: "vm", name: "db01", uid: "101" },
  requiresConfirm: true,
  held: true,
  ...extra,
});

function reconnect(w: ReturnType<typeof mount>) {
  return w.findAll("button").find((b) => b.text().startsWith("Reconnect"))!;
}

describe("DockHeldNotice", () => {
  it("reconnects a confirm-gated item with one click", async () => {
    const w = mount(DockHeldNotice, { props: { item: item({}) } });
    await reconnect(w).trigger("click");
    expect(w.emitted("resume")).toHaveLength(1);
  });

  it("needs the typed name before reconnecting a critical item", async () => {
    const w = mount(DockHeldNotice, {
      props: { item: item({ critical: true }) },
    });
    expect(reconnect(w).attributes("disabled")).toBeDefined();
    const input = w.get("input");
    await input.setValue("db0");
    await reconnect(w).trigger("click");
    expect(w.emitted("resume")).toBeUndefined();
    await input.setValue("db01");
    expect(reconnect(w).attributes("disabled")).toBeUndefined();
    await reconnect(w).trigger("click");
    expect(w.emitted("resume")).toHaveLength(1);
  });
});
