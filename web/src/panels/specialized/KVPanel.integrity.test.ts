import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { h } from "vue";
import { flushPromises, mount } from "@vue/test-utils";
import ConfirmDialog from "primevue/confirmdialog";
import { installFetch } from "@/test/fetchMock";
import { createPinia, setActivePinia } from "pinia";
import KVPanel from "./KVPanel.vue";
import { seedConnection } from "@/test/seedConnection";
import { useConnectionsStore } from "@/stores/connections";

beforeEach(() => {
  setActivePinia(createPinia());
  seedConnection();
});

interface Detail {
  key: string;
  type?: string;
  value?: unknown;
  valueEncoding?: string;
  readOnly?: string;
  truncated?: boolean;
  keyEncoding?: string;
  label?: string;
}

interface Call {
  method: string;
  url: URL;
  body: Record<string, unknown> | null;
}

const calls: Call[] = [];
const mounted: { unmount: () => void }[] = [];

function install(
  pages: Record<string, { items: Detail[]; nextCursor: string }>,
  details: Record<string, Detail>,
) {
  calls.length = 0;
  return installFetch((raw, init) => {
    const url = new URL(raw, "http://h");
    const method = init?.method ?? "GET";
    const body =
      typeof init?.body === "string"
        ? (JSON.parse(init.body) as Record<string, unknown>)
        : null;
    calls.push({ method, url, body });
    if (raw.includes("kv.list")) {
      return { body: pages[url.searchParams.get("cursor") ?? ""] };
    }
    if (raw.includes("kv.read")) {
      const key = url.searchParams.get("p.key") ?? "";
      return { body: details[key] ?? { key, type: "string", value: "v" } };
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
            createRouteId: "kv.write",
            deleteRouteId: "kv.delete",
            writable: true,
            valueTypes: ["string", "hash", "list"],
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
  const found = [...document.body.querySelectorAll("button")]
    .filter((b) => b.textContent?.trim() === label)
    .at(-1);
  if (!found) throw new Error(`no button ${label}`);
  return found;
}

function editor(w: ReturnType<typeof mountPanel>) {
  return w.findComponent({ name: "CodeTextEditor" });
}

function button(w: ReturnType<typeof mountPanel>, label: string) {
  const found = w
    .findAll("button")
    .filter((b) => b.text().trim() === label)
    .at(-1);
  if (!found) throw new Error(`no button ${label}`);
  return found;
}

function writes(method: string): Call[] {
  return calls.filter((c) => c.method === method);
}

describe("KVPanel data safety", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    while (mounted.length) mounted.pop()!.unmount();
  });

  it("shows a truncated value read-only and never offers to save it", async () => {
    install(
      { "": { items: [{ key: "big", type: "hash" }], nextCursor: "" } },
      {
        big: {
          key: "big",
          type: "hash",
          value: { a: "1" },
          truncated: true,
          readOnly: "Showing the first 500 of 9000 items.",
        },
      },
    );
    const w = mountPanel();
    await flushPromises();

    expect(w.text()).toContain("Showing the first 500 of 9000 items.");
    expect(editor(w).props("readonly")).toBe(true);
    expect(w.findAll("button").some((b) => b.text().trim() === "Save")).toBe(
      false,
    );
  });

  it("shows binary values as a hex dump and keeps them read-only", async () => {
    install(
      { "": { items: [{ key: "bin" }], nextCursor: "" } },
      {
        bin: {
          key: "bin",
          type: "string",
          value: btoa("\xff\x00AB"),
          valueEncoding: "base64",
        },
      },
    );
    const w = mountPanel();
    await flushPromises();

    expect(editor(w).props("value")).toContain("ff 00 41 42");
    expect(editor(w).props("readonly")).toBe(true);
    expect(w.text()).toContain("binary");
  });

  it("refuses to save a structured value that is not valid JSON", async () => {
    install(
      { "": { items: [{ key: "h", type: "hash" }], nextCursor: "" } },
      { h: { key: "h", type: "hash", value: { a: "1" } } },
    );
    const w = mountPanel();
    await flushPromises();

    editor(w).vm.$emit("update:value", '{"a": "2",}');
    await flushPromises();
    await button(w, "Save").trigger("click");
    await flushPromises();

    expect(writes("PUT")).toHaveLength(0);
    expect(w.text()).toContain("not valid JSON");
  });

  it("asks before deleting a key", async () => {
    install({ "": { items: [{ key: "k" }], nextCursor: "" } }, {});
    const w = mountPanel();
    await flushPromises();

    await button(w, "Delete").trigger("click");
    await flushPromises();
    const dialog = document.body.querySelector('[role="alertdialog"]');
    expect(dialog?.textContent).toContain('Delete "k"?');
    bodyButton("Cancel").click();
    await flushPromises();
    expect(writes("DELETE")).toHaveLength(0);

    await button(w, "Delete").trigger("click");
    await flushPromises();
    bodyButton("Delete").click();
    await flushPromises();
    expect(writes("DELETE")).toHaveLength(1);
    expect(w.text()).toContain("No keys.");
  });

  it("asks for the typed name instead of the plain dialog on a privileged delete", async () => {
    seedConnection({ privilegedRoutes: ["kv.delete"] });
    install({ "": { items: [{ key: "k" }], nextCursor: "" } }, {});
    const w = mountPanel();
    await flushPromises();

    await button(w, "Delete").trigger("click");
    await flushPromises();
    expect(document.body.querySelector('[role="alertdialog"]')).toBeNull();
    const dialog = document.body.querySelector('[role="dialog"]');
    expect(dialog?.textContent).toContain("Delete prod");
    const typed = dialog!.querySelector("input") as HTMLInputElement;
    typed.value = "prod";
    typed.dispatchEvent(new Event("input"));
    await flushPromises();
    typed.dispatchEvent(
      new KeyboardEvent("keydown", {
        key: "Enter",
        bubbles: true,
        cancelable: true,
      }),
    );
    await flushPromises();
    expect(writes("DELETE")).toHaveLength(1);
  });

  it("offers no writes until the connection's projection is known", async () => {
    useConnectionsStore().projections = {};
    install({ "": { items: [{ key: "k" }], nextCursor: "" } }, {});
    const w = mountPanel();
    await flushPromises();
    const del = w.findAll("button").find((b) => b.text() === "Delete");
    expect(del === undefined || del.attributes("disabled") !== undefined).toBe(
      true,
    );
  });

  it("keeps a saved key selected even when it came from a later page", async () => {
    install(
      {
        "": { items: [{ key: "a" }], nextCursor: "7" },
        "7": { items: [{ key: "z" }], nextCursor: "" },
      },
      { z: { key: "z", type: "string", value: "old" } },
    );
    const w = mountPanel();
    await flushPromises();
    await button(w, "Load more").trigger("click");
    await flushPromises();
    await w
      .findAll("tr")
      .find((r) => r.text().includes("z"))!
      .trigger("click");
    await flushPromises();
    const listed = calls.filter((c) => c.url.href.includes("kv.list")).length;

    editor(w).vm.$emit("update:value", "new");
    await flushPromises();
    await button(w, "Save").trigger("click");
    await flushPromises();

    expect(writes("PUT")[0].url.searchParams.get("p.key")).toBe("z");
    expect(calls.filter((c) => c.url.href.includes("kv.list"))).toHaveLength(
      listed,
    );
    expect(calls.at(-1)!.url.searchParams.get("p.key")).toBe("z");
    expect(w.text()).toContain("z");
  });

  it("keeps the open value, and an edit made meanwhile, through a filter reload", async () => {
    install(
      { "": { items: [{ key: "a" }, { key: "b" }], nextCursor: "" } },
      { a: { key: "a", type: "string", value: "v" } },
    );
    const respond = globalThis.fetch;
    let release!: () => void;
    const held = new Promise<void>((resolve) => (release = resolve));
    let filtering = false;
    vi.stubGlobal(
      "fetch",
      async (input: RequestInfo | URL, init?: RequestInit) => {
        if (String(input).includes("filter=a")) {
          filtering = true;
          await held;
        }
        return respond(input, init);
      },
    );
    const w = mountPanel();
    await flushPromises();
    const reads = () => calls.filter((c) => c.url.href.includes("kv.read"));
    expect(reads()).toHaveLength(1);

    await w.get('input[aria-label="Filter keys"]').setValue("a");
    await vi.waitFor(() => expect(filtering).toBe(true));
    editor(w).vm.$emit("update:value", "edited");
    await flushPromises();
    release();
    await flushPromises();

    expect(calls.at(-1)!.url.searchParams.get("filter")).toBe("a");
    expect(editor(w).props("value")).toBe("edited");
    expect(reads()).toHaveLength(1);
  });

  it("addresses binary keys by their encoded form and shows a readable label", async () => {
    const encoded = btoa("\xffkey");
    install(
      {
        "": {
          items: [{ key: encoded, keyEncoding: "base64", label: "\\xffkey" }],
          nextCursor: "",
        },
      },
      {},
    );
    const w = mountPanel();
    await flushPromises();

    expect(w.text()).toContain("\\xffkey");
    const read = calls.find((c) => c.url.href.includes("kv.read"))!;
    expect(read.url.searchParams.get("p.key")).toBe(encoded);
    expect(read.url.searchParams.get("p.keyEncoding")).toBe("base64");
  });

  it("creates a key with exactly the name typed", async () => {
    install({ "": { items: [], nextCursor: "" } }, {});
    const w = mountPanel();
    await flushPromises();

    await button(w, "New").trigger("click");
    await flushPromises();
    const name = document.body.querySelector<HTMLInputElement>(
      'input[aria-label="New key"]',
    )!;
    name.value = " spaced ";
    name.dispatchEvent(new Event("input"));
    await flushPromises();
    const create = [...document.body.querySelectorAll("button")]
      .filter((b) => b.textContent?.trim() === "Create")
      .at(-1)!;
    create.click();
    await flushPromises();

    expect(writes("PUT")[0].url.searchParams.get("p.key")).toBe(" spaced ");
  });
});
