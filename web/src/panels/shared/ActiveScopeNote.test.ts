import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { describe, expect, it } from "vitest";
import ActiveScopeNote from "./ActiveScopeNote.vue";
import { useConnectionsStore } from "@/stores/connections";
import { useScopeStore } from "@/stores/scope";

describe("ActiveScopeNote", () => {
  it("names the scope an action runs under, and nothing when unscoped", async () => {
    setActivePinia(createPinia());
    const connections = useConnectionsStore();
    connections.connections = [{ id: "c1", protocol: "kubernetes" } as never];
    connections.projections = {
      kubernetes: {
        scope: [
          { param: "context", label: "Context" },
          { param: "namespace", label: "Namespace" },
        ],
      } as never,
    };
    const scope = useScopeStore();
    scope.configure("c1", [{ param: "context" }, { param: "namespace" }]);
    const w = mount(ActiveScopeNote, { props: { connectionId: "c1" } });
    expect(w.find('[data-test="active-scope"]').exists()).toBe(false);

    scope.set("c1", "context", "restricted");
    await w.vm.$nextTick();
    expect(w.get('[data-test="active-scope"]').text()).toBe(
      "Context: restricted",
    );
  });
});
