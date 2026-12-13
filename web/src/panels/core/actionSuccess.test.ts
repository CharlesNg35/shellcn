import { describe, it, expect, beforeEach, vi } from "vitest";
import { createPinia, setActivePinia } from "pinia";
import { computed } from "vue";

vi.mock("@/composables/useNotify", () => ({
  useNotify: () => ({ success: () => {}, error: () => {} }),
}));

import { invalidatesWorkspace, useActionSuccess } from "./actionSuccess";
import { useDockStore } from "@/stores/dock";
import { useWorkspaceInvalidationStore } from "@/stores/workspaceInvalidation";
import { PanelType } from "@/types/projection";

describe("useActionSuccess open_panel effect", () => {
  beforeEach(() => setActivePinia(createPinia()));

  it("opens a dock panel resolving ${response.x} and ${resource.x}", async () => {
    const runtime = {
      connectionId: () => "c1",
      tabs: computed(() => []),
      resolvePanel: () => PanelType.Terminal,
      selectTab: () => {},
      context: () => ({
        resource: { kind: "pod", name: "web", namespace: "default", uid: "u1" },
      }),
    };
    const action = {
      id: "debug",
      label: "Debug",
      routeId: "x",
      requiresConfirm: true,
      onSuccess: {
        effects: [
          {
            type: "open_panel",
            openPanel: {
              open: "dock",
              panel: PanelType.Terminal,
              title: "Debug · ${response.name}",
              source: {
                routeId: "kubernetes.pod.exec",
                method: "WS",
                params: {
                  container: "${response.container}",
                  name: "${resource.name}",
                },
              },
            },
          },
        ],
      },
    } as never;

    await useActionSuccess(runtime).run(action, {
      container: "debugger-abc",
      name: "web",
    });

    const items = useDockStore().state("c1").items;
    expect(items).toHaveLength(1);
    expect(items[0].panel).toBe(PanelType.Terminal);
    expect(items[0].source.params?.container).toBe("debugger-abc");
    expect(items[0].source.params?.name).toBe("web");
    expect(items[0].title).toBe("Debug · web"); // title interpolates ${response.name}
    expect(items[0]).toMatchObject({
      fromResponse: true,
      requiresConfirm: true,
      restoreTitle: "Debug",
    });
  });
});

describe("useActionSuccess invalidation", () => {
  beforeEach(() => setActivePinia(createPinia()));

  const runtime = {
    connectionId: () => "c1",
    tabs: computed(() => []),
    resolvePanel: () => PanelType.Table,
    selectTab: () => {},
  };

  it("marks the connection's panels stale after a change", async () => {
    await useActionSuccess(runtime).run({
      id: "add",
      label: "Add member",
      routeId: "r.add",
      risk: "write",
    } as never);
    const store = useWorkspaceInvalidationStore();
    expect(store.version("c1")).toBe(1);
    expect(store.last("c1")).toMatchObject({ routeId: "r.add", source: "ui" });
  });

  it("leaves panels alone after a read or an action that only opens something", async () => {
    await useActionSuccess(runtime).run({
      id: "view",
      label: "View",
      routeId: "r.get",
      risk: "safe",
    } as never);
    await useActionSuccess(runtime).run({
      id: "dl",
      label: "Export",
      routeId: "r.url",
      risk: "write",
      open: "url",
    } as never);
    expect(useWorkspaceInvalidationStore().version("c1")).toBe(0);
  });
});

describe("invalidatesWorkspace", () => {
  it("is true only for actions that change something", () => {
    expect(invalidatesWorkspace({ risk: "destructive" } as never)).toBe(true);
    expect(invalidatesWorkspace({ risk: "safe" } as never)).toBe(false);
    expect(invalidatesWorkspace({ risk: "write", open: "dock" } as never)).toBe(
      false,
    );
  });
});
