import { describe, expect, it, vi } from "vitest";
import { defineComponent } from "vue";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import type { Action, ResourceType } from "@/types/projection";
import { RiskLevel, withRowRef } from "@/types/projection";
import { useTreeNodeMenu, type TreeMenuTarget } from "./useTreeNodeMenu";

const restart = {
  id: "pod.restart",
  label: "Restart",
  routeId: "k8s.pod.restart",
  risk: RiskLevel.Write,
} as Action;
const logs = {
  id: "pod.logs",
  label: "Logs",
  routeId: "k8s.pod.logs",
  risk: RiskLevel.Safe,
} as Action;
const pods = {
  kind: "pod",
  title: "Pods",
  actions: { row: ["pod.restart"], detail: ["pod.logs", "pod.restart"] },
} as unknown as ResourceType;

function setup() {
  setActivePinia(createPinia());
  const calls = { open: vi.fn(), openPinned: vi.fn(), refresh: vi.fn() };
  let menu!: ReturnType<typeof useTreeNodeMenu>;
  mount(
    defineComponent({
      setup() {
        menu = useTreeNodeMenu({
          connectionId: () => "c1",
          actions: () => [restart, logs],
          resource: (kind) => (kind === "pod" ? pods : undefined),
          onDone: vi.fn(),
          ...calls,
        });
        return () => null;
      },
    }),
  );
  return { menu, calls };
}

const podNode: TreeMenuTarget = {
  key: "pod:web",
  label: "web",
  row: withRowRef({}, { kind: "pod", uid: "u1", name: "web" }),
  qualifier: "Workloads",
  expandable: true,
};

function labels(items: { label?: unknown; separator?: boolean }[]) {
  return items.map((i) => (i.separator ? "—" : String(i.label)));
}

describe("useTreeNodeMenu", () => {
  it("offers navigation, then the resource's row and detail actions once each", () => {
    const { menu, calls } = setup();
    menu.target.value = podNode;
    expect(labels(menu.model.value)).toEqual([
      "Open",
      "Open in a new tab",
      "Refresh",
      "—",
      "Restart",
      "Logs",
    ]);
    menu.model.value[1]!.command!({} as never);
    expect(calls.openPinned).toHaveBeenCalledWith(podNode);
    menu.model.value[2]!.command!({} as never);
    expect(calls.refresh).toHaveBeenCalledWith(podNode);
  });

  it("keeps a leaf group to navigation only", () => {
    const { menu } = setup();
    menu.target.value = {
      key: "overview",
      label: "Overview",
      groupKey: "overview",
      qualifier: "",
      expandable: false,
    };
    expect(labels(menu.model.value)).toEqual(["Open", "Open in a new tab"]);
  });
});
