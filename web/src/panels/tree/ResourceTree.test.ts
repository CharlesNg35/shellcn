import { describe, it, expect } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import ResourceTree from "./ResourceTree.vue";
import { installFetch } from "@/test/fetchMock";
import type { TreeGroup } from "@/types/projection";

const groups: TreeGroup[] = [
  {
    key: "workloads",
    label: "Workloads",
    source: { routeId: "k8s.tree.workloads" },
  },
];

const twoGroups: TreeGroup[] = [
  ...groups,
  { key: "overview", label: "Overview" },
];

function mountTree(list: TreeGroup[] = groups) {
  return mount(ResourceTree, {
    props: { connectionId: "c1", groups: list },
    global: { stubs: { AppIcon: true } },
  });
}

describe("ResourceTree", () => {
  it("expands a lone root group and loads its children", async () => {
    const requests: string[] = [];
    installFetch((url) => {
      requests.push(String(url));
      return { body: { items: [{ key: "kind:pod", label: "Pods" }] } };
    });
    const w = mountTree();
    await flushPromises();
    const dt = w.findComponent({ name: "Tree" });
    expect(dt.props("expandedKeys")).toMatchObject({ workloads: true });
    expect(requests).toHaveLength(1);
    expect(dt.props("value")[0].children).toHaveLength(1);
  });

  it("leaves several root groups collapsed", async () => {
    installFetch(() => ({ body: { items: [] } }));
    const w = mountTree(twoGroups);
    await flushPromises();
    expect(w.findComponent({ name: "Tree" }).props("expandedKeys")).toEqual({});
  });

  it("emits select-group when a top-level group is clicked", async () => {
    const w = mountTree();
    const dt = w.findComponent({ name: "Tree" });
    dt.vm.$emit("node-select", {
      key: "workloads",
      children: [],
      data: { isGroup: true, source: groups[0].source },
    });
    await w.vm.$nextTick();
    expect(w.emitted("select-group")?.[0]).toEqual(["workloads"]);
  });

  it("uses a full-height scroll region for workspace navigation", () => {
    const w = mountTree();
    const tree = w.findComponent({ name: "Tree" });

    expect(tree.classes()).toEqual(
      expect.arrayContaining(["h-full", "min-h-0"]),
    );
    expect(tree.props("pt")).toBeUndefined();
  });

  it("emits select-list with the kind for a list-opening node", async () => {
    const w = mountTree();
    const dt = w.findComponent({ name: "Tree" });
    dt.vm.$emit("node-select", {
      key: "wl:pods",
      leaf: true,
      data: { resourceKind: "pod" },
    });
    await w.vm.$nextTick();
    expect(w.emitted("select-list")?.[0]).toEqual(["pod", undefined]);
    expect(w.emitted("select-node")).toBeUndefined();
  });

  it("passes scoping params on a list node (e.g. a namespace)", async () => {
    const w = mountTree();
    const dt = w.findComponent({ name: "Tree" });
    dt.vm.$emit("node-select", {
      key: "ns:prod:pods",
      leaf: true,
      data: { resourceKind: "pod", listParams: { namespace: "prod" } },
    });
    await w.vm.$nextTick();
    expect(w.emitted("select-list")?.[0]).toEqual([
      "pod",
      { namespace: "prod" },
    ]);
  });

  it("emits select-node for a leaf with a ref (detail)", async () => {
    const w = mountTree();
    const dt = w.findComponent({ name: "Tree" });
    const row = { ref: { kind: "pod", name: "p", uid: "p1" } };
    dt.vm.$emit("node-select", { key: "p1", leaf: true, data: { row } });
    await w.vm.$nextTick();
    expect(w.emitted("select-node")?.[0]).toEqual([row, "", undefined]);
  });

  it("emits the intermediate ancestor path as the tab qualifier", async () => {
    const w = mountTree();
    const dt = w.findComponent({ name: "Tree" });
    const row = {
      ref: { kind: "table", name: "users", uid: "app.public.users" },
    };
    dt.vm.$emit("node-select", {
      key: "t1",
      leaf: true,
      data: {
        row,
        groupLabel: "Databases",
        parentPath: ["app", "public"],
        parentParams: { database: "app", schema: "public" },
      },
    });
    await w.vm.$nextTick();
    expect(w.emitted("select-node")?.[0]).toEqual([
      row,
      "app / public",
      { database: "app", schema: "public" },
    ]);
  });

  it("falls back to the root group name for a node directly under it", async () => {
    const w = mountTree();
    const dt = w.findComponent({ name: "Tree" });
    const row = { ref: { kind: "container", name: "web", uid: "c1" } };
    dt.vm.$emit("node-select", {
      key: "c1",
      leaf: true,
      data: { row, groupLabel: "Containers", parentPath: [] },
    });
    await w.vm.$nextTick();
    expect(w.emitted("select-node")?.[0]).toEqual([
      row,
      "Containers",
      undefined,
    ]);
  });

  it("keeps the parent category expanded when a child list node is selected", async () => {
    const w = mountTree();
    const dt = w.findComponent({ name: "Tree" });
    dt.vm.$emit("node-select", {
      key: "workloads",
      leaf: false,
      children: [],
      data: { isGroup: true, source: groups[0].source },
    });
    await w.vm.$nextTick();
    expect(dt.props("expandedKeys")).toMatchObject({ workloads: true });

    dt.vm.$emit("update:expanded-keys", {});
    dt.vm.$emit("node-select", {
      key: "kind:pod",
      leaf: true,
      data: { resourceKind: "pod" },
    });
    await w.vm.$nextTick();

    expect(w.emitted("select-list")?.at(-1)).toEqual(["pod", undefined]);
    expect(dt.props("expandedKeys")).toMatchObject({ workloads: true });
  });

  it("does not change expansion when history restores a selected view", async () => {
    const w = mountTree(twoGroups);
    const dt = w.findComponent({ name: "Tree" });
    await w.setProps({ selectedGroup: "workloads" });
    expect(dt.props("expandedKeys")).toEqual({});

    dt.vm.$emit("node-select", {
      key: "workloads",
      leaf: false,
      children: [],
      data: { isGroup: true, source: groups[0].source },
    });
    await w.vm.$nextTick();
    expect(dt.props("expandedKeys")).toMatchObject({ workloads: true });

    await w.setProps({ selectedUid: "pod-1", selectedGroup: undefined });
    expect(dt.props("expandedKeys")).toMatchObject({ workloads: true });
  });

  it("collapses a category only from the explicit node-collapse event", async () => {
    const w = mountTree();
    const dt = w.findComponent({ name: "Tree" });
    const workloads = {
      key: "workloads",
      leaf: false,
      children: [],
      data: { isGroup: true, source: groups[0].source },
    };
    dt.vm.$emit("node-select", workloads);
    await w.vm.$nextTick();
    dt.vm.$emit("node-collapse", workloads);
    await w.vm.$nextTick();
    expect(dt.props("expandedKeys")).not.toHaveProperty("workloads");
  });

  it("reloads expanded branches on refresh without collapsing them", async () => {
    const requests: string[] = [];
    installFetch((url) => {
      requests.push(String(url));
      return {
        body: {
          items: [
            {
              key: "kind:pod",
              label: "Pods",
              resourceKind: "pod",
            },
          ],
        },
      };
    });
    const w = mountTree(twoGroups);
    const dt = w.findComponent({ name: "Tree" });
    const root = dt.props("value")[0];

    dt.vm.$emit("node-expand", root);
    await flushPromises();
    expect(dt.props("expandedKeys")).toMatchObject({ workloads: true });
    expect(requests).toHaveLength(1);

    await w.setProps({ refreshKey: "namespace=prod" });
    await w.vm.$nextTick();
    expect(dt.props("value")[0].loading).not.toBe(true);
    await flushPromises();

    expect(dt.props("expandedKeys")).toMatchObject({ workloads: true });
    expect(requests).toHaveLength(2);
  });

  it("patches refreshed expanded branches without replacing loaded descendants", async () => {
    const calls: string[] = [];
    installFetch((url) => {
      calls.push(String(url));
      if (url.includes("k8s.tree.namespace")) {
        return {
          body: {
            items: [
              {
                key: "pod:api",
                label: calls.length > 3 ? "api-updated" : "api",
                ref: { kind: "pod", name: "api", uid: "pod-api" },
              },
            ],
          },
        };
      }
      return {
        body: {
          items: [
            {
              key: "ns:prod",
              label: calls.length > 2 ? "prod-updated" : "prod",
              ref: { kind: "namespace", name: "prod", uid: "ns-prod" },
              childrenSource: { routeId: "k8s.tree.namespace" },
            },
          ],
        },
      };
    });
    const w = mountTree();
    const dt = w.findComponent({ name: "Tree" });
    const root = dt.props("value")[0];

    dt.vm.$emit("node-expand", root);
    await flushPromises();
    const namespace = root.children[0];

    dt.vm.$emit("node-expand", namespace);
    await flushPromises();
    const pod = namespace.children[0];

    await w.setProps({ refreshKey: "refresh-1" });
    await flushPromises();

    const refreshedNamespace = root.children[0];
    expect(refreshedNamespace).toBe(namespace);
    expect(refreshedNamespace.label).toBe("prod-updated");
    expect(refreshedNamespace.children[0]).toBe(pod);
    expect(refreshedNamespace.children[0].label).toBe("api-updated");
  });

  it("shows a failed expand in place and retries it", async () => {
    let fail = true;
    installFetch(() =>
      fail
        ? { status: 500, body: { error: "upstream unavailable" } }
        : {
            body: {
              items: [
                {
                  key: "pod:api",
                  label: "api",
                  ref: { kind: "pod", name: "api", uid: "pod-api" },
                },
              ],
            },
          },
    );
    const w = mountTree();
    const dt = w.findComponent({ name: "Tree" });
    const root = dt.props("value")[0];

    dt.vm.$emit("node-expand", root);
    await flushPromises();
    expect(root.children).toHaveLength(1);
    expect(root.children[0].data.isError).toBe(true);
    expect(w.find('[data-test="tree-load-error"]').text()).toContain("Retry");

    fail = false;
    dt.vm.$emit("node-select", root.children[0]);
    await flushPromises();
    expect(root.children.map((c: { label: string }) => c.label)).toEqual([
      "api",
    ]);
  });

  it("names items from their own row rather than a bare aria-label", async () => {
    installFetch((url) =>
      String(url).includes("count")
        ? { body: { value: 12 } }
        : { body: { items: [] } },
    );
    const w = mountTree([
      {
        key: "tables",
        label: "Tables",
        badge: { source: { routeId: "count" } },
      },
      { key: "views", label: "Views" },
    ] as TreeGroup[]);
    await flushPromises();
    const items = w.findAll('[role="treeitem"]');
    expect(items.map((li) => li.attributes("aria-label"))).toEqual([
      undefined,
      undefined,
    ]);
    expect(items[0].find('[data-pc-section="nodecontent"]').text()).toMatch(
      /Tables\s*12/,
    );
  });

  it("opens a node menu on right-click and from Shift+F10 on the focused item", async () => {
    installFetch(() => ({
      body: {
        items: [
          {
            key: "pod:web",
            label: "web",
            ref: { kind: "pod", uid: "u1", name: "web" },
            data: { phase: "Running" },
          },
        ],
      },
    }));
    const w = mount(ResourceTree, {
      props: { connectionId: "c1", groups },
      global: { stubs: { AppIcon: true } },
      attachTo: document.body,
    });
    await flushPromises();

    const label = w.get('[data-node-key="pod:web"]');
    await label.trigger("contextmenu");
    const [target, at] = w.emitted("node-menu")![0] as [
      { key: string; row?: { ref?: { uid: string } }; qualifier: string },
      unknown,
    ];
    expect(target.key).toBe("pod:web");
    expect(target.row?.ref?.uid).toBe("u1");
    expect(target.qualifier).toBe("Workloads");
    expect(at).toBeInstanceOf(MouseEvent);

    const item = label.element.closest('[role="treeitem"]') as HTMLElement;
    item.dispatchEvent(
      new KeyboardEvent("keydown", {
        key: "F10",
        shiftKey: true,
        bubbles: true,
      }),
    );
    expect(w.emitted("node-menu")).toHaveLength(2);
    expect(w.emitted("node-menu")![1]![1]).toBe(item);
    w.unmount();
  });
});

describe("ResourceTree name", () => {
  it("names the tree from its connection", async () => {
    installFetch(() => ({ body: { items: [] } }));
    const w = mount(ResourceTree, {
      props: {
        connectionId: "c1",
        connectionName: "prod-db",
        groups: twoGroups,
      },
      global: { stubs: { AppIcon: true } },
    });
    await flushPromises();
    expect(w.get('[role="tree"]').attributes("aria-label")).toBe(
      "Resources, prod-db",
    );
  });

  it("falls back to a generic name before the connection is known", async () => {
    installFetch(() => ({ body: { items: [] } }));
    const w = mountTree(twoGroups);
    await flushPromises();
    expect(w.get('[role="tree"]').attributes("aria-label")).toBe("Resources");
  });
});
