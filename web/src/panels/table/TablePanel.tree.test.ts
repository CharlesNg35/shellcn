import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { mount, flushPromises, type VueWrapper } from "@vue/test-utils";
import { setActivePinia, createPinia } from "pinia";
import { installFetch } from "@/test/fetchMock";
import { seedConnection } from "@/test/seedConnection";
import TablePanel from "./TablePanel.vue";
import type { Column, TableControl, TableTree } from "@/types/projection";

const columns: Column[] = [
  { key: "name", label: "Name" },
  { key: "cpu", label: "CPU" },
];
const tree: TableTree = {
  idKey: "pid",
  hasChildrenKey: "kids",
  parentParam: "parent",
};
const treeView: TableControl = { param: "tree", label: "Tree view", on: "1" };

type Proc = { pid: number; ppid: number; name: string; cpu: number };
const procs: Proc[] = [
  { pid: 1, ppid: 0, name: "init", cpu: 1 },
  { pid: 2, ppid: 0, name: "kthreadd", cpu: 0 },
  { pid: 10, ppid: 1, name: "sshd", cpu: 2 },
  { pid: 11, ppid: 1, name: "cron", cpu: 3 },
  { pid: 12, ppid: 10, name: "bash", cpu: 4 },
];

let urls: URL[] = [];
let childLimit = 1000;

beforeEach(() => {
  localStorage.clear();
  setActivePinia(createPinia());
  seedConnection();
  urls = [];
  childLimit = 1000;
  installFetch((url) => {
    const u = new URL(url, "http://h");
    urls.push(u);
    const parent = u.searchParams.get("p.parent");
    const treeOn =
      u.searchParams.get("p.tree") || !u.searchParams.has("p.flat");
    let rows = procs;
    if (treeOn && !u.searchParams.get("filter")) {
      rows = procs.filter((p) =>
        parent ? String(p.ppid) === parent : p.ppid === 0,
      );
    }
    const offset = Number(u.searchParams.get("cursor") || 0);
    const limit = parent ? childLimit : 1000;
    const page = rows.slice(offset, offset + limit).map((p) => ({
      ...p,
      kids: procs.some((c) => c.ppid === p.pid),
    }));
    const next = offset + limit < rows.length ? String(offset + limit) : "";
    return { body: { items: page, nextCursor: next, total: rows.length } };
  });
});
afterEach(() => {
  document.body.innerHTML = "";
  vi.unstubAllGlobals();
});

function mountTable(config: Record<string, unknown>) {
  return mount(TablePanel, {
    attachTo: document.body,
    props: {
      connectionId: "c1",
      source: { routeId: "sm.procs" },
      config: { columns, tree, ...config },
    },
  });
}

function names(w: VueWrapper): string[] {
  return w
    .findAll("tbody tr[data-rid]")
    .map((tr) => tr.find("td[data-col='name']").text());
}
function row(w: VueWrapper, name: string) {
  return w
    .findAll("tbody tr[data-rid]")
    .find((tr) => tr.find("td[data-col='name']").text() === name)!;
}
async function key(w: VueWrapper, name: string, k: string) {
  const cell = row(w, name).find("td[data-col='name']");
  (cell.element as HTMLElement).focus();
  await cell.trigger("keydown", { key: k });
  await flushPromises();
}

describe("TablePanel tree rows", () => {
  it("shows the roots as a treegrid with tree positions", async () => {
    const w = mountTable({});
    await flushPromises();
    expect(w.get("table").attributes("role")).toBe("treegrid");
    expect(names(w)).toEqual(["init", "kthreadd"]);
    const init = row(w, "init");
    expect(init.attributes()).toMatchObject({
      "aria-level": "1",
      "aria-posinset": "1",
      "aria-setsize": "2",
      "aria-expanded": "false",
    });
    expect(row(w, "kthreadd").attributes("aria-expanded")).toBeUndefined();
    expect(row(w, "kthreadd").find('[data-test="tree-toggle"]').exists()).toBe(
      false,
    );
    w.unmount();
  });

  it("loads children when the chevron is clicked and hides them again", async () => {
    const w = mountTable({});
    await flushPromises();
    await row(w, "init").get('[data-test="tree-toggle"]').trigger("click");
    await flushPromises();
    expect(urls.at(-1)!.searchParams.get("p.parent")).toBe("1");
    expect(names(w)).toEqual(["init", "sshd", "cron", "kthreadd"]);
    expect(row(w, "sshd").attributes()).toMatchObject({
      "aria-level": "2",
      "aria-setsize": "2",
    });
    expect(row(w, "init").attributes("aria-expanded")).toBe("true");
    await row(w, "init").get('[data-test="tree-toggle"]').trigger("click");
    expect(names(w)).toEqual(["init", "kthreadd"]);
    w.unmount();
  });

  it("expands with Right, collapses with Left and moves to the parent", async () => {
    const w = mountTable({});
    await flushPromises();
    await key(w, "init", "ArrowRight");
    expect(names(w)).toEqual(["init", "sshd", "cron", "kthreadd"]);
    await key(w, "sshd", "Enter");
    expect(names(w)).toEqual(["init", "sshd", "bash", "cron", "kthreadd"]);
    await key(w, "bash", "ArrowLeft");
    expect(document.activeElement).toBe(
      row(w, "sshd").find("td[data-col='name']").element,
    );
    await key(w, "sshd", "ArrowLeft");
    expect(names(w)).toEqual(["init", "sshd", "cron", "kthreadd"]);
    w.unmount();
  });

  it("pages a large family through a load-more row", async () => {
    childLimit = 1;
    const w = mountTable({});
    await flushPromises();
    await key(w, "init", "ArrowRight");
    expect(names(w)).toEqual(["init", "sshd", "Load more…", "kthreadd"]);
    expect(
      w
        .get("tr[data-tree-more]")
        .find('[data-test="row-menu-button"]')
        .exists(),
    ).toBe(false);
    const more = w.get('[data-test="tree-load-more"]');
    await more.trigger("click");
    await flushPromises();
    expect(urls.at(-1)!.searchParams.get("cursor")).toBe("1");
    expect(names(w)).toEqual(["init", "sshd", "cron", "kthreadd"]);
    w.unmount();
  });

  it("lists rows flat while its toggle is off", async () => {
    const w = mountTable({
      tree: { ...tree, whenParam: "tree" },
      controls: [treeView],
    });
    await flushPromises();
    expect(w.get("table").attributes("role")).toBe("grid");
    await w.get('[data-test="table-control-tree"] input').setValue(true);
    await flushPromises();
    expect(urls.at(-1)!.searchParams.get("p.tree")).toBe("1");
    expect(w.get("table").attributes("role")).toBe("treegrid");
    w.unmount();
  });

  it("keeps a selected child through an auto-refresh", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    try {
      const w = mountTable({ selectable: true, refreshIntervalMs: 1000 });
      await flushPromises();
      await key(w, "init", "ArrowRight");
      await key(w, "sshd", " ");
      expect(row(w, "sshd").attributes("data-p-selected")).toBe("true");
      vi.advanceTimersByTime(1000);
      await flushPromises();
      expect(urls.at(-1)!.searchParams.get("p.parent")).toBe("1");
      expect(row(w, "sshd").attributes("data-p-selected")).toBe("true");
      expect(w.findAll('tr[data-p-selected="true"]')).toHaveLength(1);
      w.unmount();
    } finally {
      vi.useRealTimers();
    }
  });

  it("deselects rows a collapse hides and says so", async () => {
    const w = mountTable({ selectable: true });
    await flushPromises();
    await key(w, "init", "ArrowRight");
    await key(w, "sshd", " ");
    await key(w, "cron", " ");
    await key(w, "kthreadd", " ");
    expect(w.findAll('tr[data-p-selected="true"]')).toHaveLength(3);
    await key(w, "init", "ArrowLeft");
    expect(names(w)).toEqual(["init", "kthreadd"]);
    expect(w.findAll('tr[data-p-selected="true"]')).toHaveLength(1);
    expect(row(w, "kthreadd").attributes("data-p-selected")).toBe("true");
    expect(w.get('[data-test="grid-announcer"]').text()).toBe(
      "Collapsed, 2 hidden rows deselected",
    );
    w.unmount();
  });

  it("gives a paged family an unknown size and the load-more row no position", async () => {
    childLimit = 1;
    const w = mountTable({});
    await flushPromises();
    expect(w.get('[data-test="grid-announcer"]').text()).toBe(
      "2 top-level rows",
    );
    await key(w, "init", "ArrowRight");
    expect(row(w, "sshd").attributes()).toMatchObject({
      "aria-level": "2",
      "aria-posinset": "1",
      "aria-setsize": "-1",
    });
    const more = w.get("tr[data-tree-more]");
    expect(more.attributes("aria-level")).toBe("2");
    expect(more.attributes("aria-posinset")).toBeUndefined();
    expect(more.attributes("aria-setsize")).toBeUndefined();
    w.unmount();
  });
});
