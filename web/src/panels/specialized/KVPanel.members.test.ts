import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { h } from "vue";
import { flushPromises, mount } from "@vue/test-utils";
import ConfirmDialog from "primevue/confirmdialog";
import { installFetch } from "@/test/fetchMock";
import { createPinia, setActivePinia } from "pinia";
import KVPanel from "./KVPanel.vue";
import { seedConnection } from "@/test/seedConnection";

beforeEach(() => {
  setActivePinia(createPinia());
  seedConnection();
});

interface Call {
  method: string;
  url: URL;
  body: Record<string, unknown> | null;
}

const calls: Call[] = [];
const mounted: { unmount: () => void }[] = [];

afterEach(() => {
  mounted.splice(0).forEach((w) => w.unmount());
});

function install(kind: "hash" | "zset" = "hash"): void {
  calls.length = 0;
  installFetch((raw, init) => {
    const url = new URL(raw, "http://h");
    const method = init?.method ?? "GET";
    const body =
      typeof init?.body === "string"
        ? (JSON.parse(init.body) as Record<string, unknown>)
        : null;
    calls.push({ method, url, body });
    if (raw.includes("kv.list"))
      return {
        body: { items: [{ key: "big", type: kind }], nextCursor: "" },
      };
    if (kind === "zset" && raw.includes("kv.read"))
      return {
        body: {
          key: "big",
          type: "zset",
          value: [{ member: "top", score: "inf" }],
          truncated: true,
          readOnly: "Showing the first 1 of 2 items.",
        },
      };
    if (kind === "zset" && raw.includes("kv.members") && method === "GET")
      return {
        body: {
          type: "zset",
          total: 2,
          items: [
            { member: "top", score: "inf" },
            { member: "mid", score: 1.5 },
          ],
        },
      };
    if (raw.includes("kv.read"))
      return {
        body: {
          key: "big",
          type: "hash",
          value: { f1: "1" },
          truncated: true,
          readOnly: "Showing the first 1 of 3 items.",
        },
      };
    if (raw.includes("kv.members") && method === "GET") {
      const cursor = url.searchParams.get("p.cursor") ?? "";
      const match = url.searchParams.get("p.match") ?? "";
      if (match)
        return {
          body: {
            type: "hash",
            total: 3,
            items: [{ member: "needle", value: "n" }],
          },
        };
      return {
        body:
          cursor === ""
            ? {
                type: "hash",
                total: 3,
                items: [
                  { member: "f1", value: "1" },
                  { member: "f2", value: "2" },
                ],
                cursor: "9",
              }
            : {
                type: "hash",
                total: 3,
                items: [{ member: "f3", value: "3" }],
              },
      };
    }
    return { body: { ok: true } };
  });
}

function mountPanel() {
  const host = document.createElement("div");
  document.body.appendChild(host);
  const w = mount(
    {
      render: () => [
        h(KVPanel, {
          connectionId: "c1",
          source: { routeId: "kv.list" },
          config: {
            readRouteId: "kv.read",
            writeRouteId: "kv.write",
            deleteRouteId: "kv.delete",
            membersRouteId: "kv.members",
            memberWriteRouteId: "kv.member.write",
            memberDeleteRouteId: "kv.member.delete",
            writable: true,
            valueTypes: ["string", "hash"],
          },
        }),
        h(ConfirmDialog),
      ],
    },
    { attachTo: host, global: { stubs: { AppIcon: true } } },
  );
  mounted.push(w);
  return w;
}

function bodyButton(label: string): HTMLButtonElement {
  const found = [...document.body.querySelectorAll("button")].find(
    (b) =>
      b.getAttribute("aria-label") === label || b.textContent?.trim() === label,
  );
  if (!found) throw new Error(`no button ${label}`);
  return found as HTMLButtonElement;
}

function input(label: string): HTMLInputElement {
  const el = document.body.querySelector<HTMLInputElement>(
    `[aria-label="${label}"]`,
  );
  if (!el) throw new Error(`no input ${label}`);
  return el;
}

async function type(label: string, value: string): Promise<void> {
  const el = input(label);
  el.value = value;
  el.dispatchEvent(new Event("input"));
  await flushPromises();
}

describe("KVPanel members", () => {
  it("pages a value too large to edit whole and edits one member", async () => {
    install();
    const w = mountPanel();
    await flushPromises();

    expect(w.text()).toContain("f1");
    expect(w.text()).toContain("f2");
    expect(w.text()).toContain("2 of 3");
    bodyButton("Load more members").click();
    await flushPromises();
    expect(w.text()).toContain("f3");
    const more = calls.find(
      (c) =>
        c.url.href.includes("kv.members") &&
        c.url.searchParams.get("p.cursor") === "9",
    );
    expect(more).toBeTruthy();

    bodyButton("Edit f2").click();
    await flushPromises();
    await type("Value", "two");
    bodyButton("Save member").click();
    await flushPromises();
    const put = calls.find((c) => c.url.href.includes("kv.member.write"));
    expect(put?.method).toBe("PUT");
    expect(put?.body).toMatchObject({
      type: "hash",
      member: "f2",
      previous: "f2",
      value: "two",
    });
    expect(put?.url.searchParams.get("p.key")).toBe("big");
  });

  it("deletes a member after confirming and finds one by pattern", async () => {
    install();
    const w = mountPanel();
    await flushPromises();

    bodyButton("Delete f1").click();
    await flushPromises();
    const accept = [
      ...document.body.querySelectorAll('[role="alertdialog"] button'),
    ].find((b) => b.textContent?.trim() === "Delete") as HTMLButtonElement;
    accept.click();
    await flushPromises();
    const del = calls.find((c) => c.url.href.includes("kv.member.delete"));
    expect(del?.body).toMatchObject({ type: "hash", member: "f1" });
    expect(w.text()).not.toContain("f1");

    await type("Filter members", "need*");
    await vi.waitFor(() =>
      expect(
        calls.some((c) => c.url.searchParams.get("p.match") === "need*"),
      ).toBe(true),
    );
    await flushPromises();
    const search = calls.find(
      (c) => c.url.searchParams.get("p.match") === "need*",
    );
    expect(search).toBeTruthy();
    expect(w.text()).toContain("needle");
  });

  it("adds a member", async () => {
    install();
    mountPanel();
    await flushPromises();
    bodyButton("Add member").click();
    await flushPromises();
    await type("Field", "new");
    await type("Value", "v");
    bodyButton("Save member").click();
    await flushPromises();
    const put = calls.find((c) => c.url.href.includes("kv.member.write"));
    expect(put?.body).toMatchObject({
      type: "hash",
      member: "new",
      value: "v",
    });
    expect(put?.body?.previous).toBeUndefined();
  });

  it("opens an exact key that the loaded pages do not contain", async () => {
    install();
    const w = mountPanel();
    await flushPromises();
    await type("Filter keys", "user:42");
    // The button shows as soon as the name is typed and is redrawn once the
    // debounced scan settles; click the settled one.
    await vi.waitFor(() =>
      expect(
        calls.some(
          (c) =>
            c.url.href.includes("kv.list") &&
            c.url.searchParams.get("filter") === "user:42",
        ),
      ).toBe(true),
    );
    await flushPromises();
    await vi.waitFor(() => bodyButton("Open key user:42"));
    bodyButton("Open key user:42").click();
    const lastRead = () =>
      calls
        .filter((c) => c.url.href.includes("kv.read"))
        .at(-1)
        ?.url.searchParams.get("p.key");
    await vi.waitFor(() => expect(lastRead()).toBe("user:42"));
    await vi.waitFor(() => expect(w.text()).toContain("user:42"));
  });

  it("shows and edits infinite scores", async () => {
    install("zset");
    const w = mountPanel();
    await flushPromises();
    expect(w.text()).toContain("inf");
    bodyButton("Edit top").click();
    await flushPromises();
    expect(input("Score").value).toBe("inf");
    await type("Score", "abc");
    expect(bodyButton("Save member").disabled).toBe(true);
    await type("Score", "-inf");
    bodyButton("Save member").click();
    await flushPromises();
    const put = calls.find((c) => c.url.href.includes("kv.member.write"));
    expect(put?.body).toMatchObject({ member: "top", score: "-inf" });
  });

  it("drops a pending member search when the panel closes", async () => {
    install();
    const w = mountPanel();
    await flushPromises();
    await type("Filter members", "need*");
    w.unmount();
    mounted.splice(0);
    await new Promise((r) => setTimeout(r, 300));
    expect(calls.some((c) => c.url.searchParams.get("p.match"))).toBe(false);
  });
});
