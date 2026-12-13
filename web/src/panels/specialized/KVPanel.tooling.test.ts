import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { installFetch } from "@/test/fetchMock";
import { useConnectionStatusStore } from "@/stores/connectionStatus";
import { ConnectionSessionState } from "@/api/connectionSession";
import KVPanel from "./KVPanel.vue";
import { seedConnection } from "@/test/seedConnection";

interface Call {
  url: string;
  method: string;
  body: Record<string, unknown> | null;
}

const calls: Call[] = [];
let writeStatus = 200;

const config = {
  readRouteId: "kv.read",
  writeRouteId: "kv.write",
  deleteRouteId: "kv.delete",
  createRouteId: "kv.write",
  expireRouteId: "kv.expire",
  renameRouteId: "kv.rename",
  copyRouteId: "kv.copy",
  originalKey: "original",
  writable: true,
  valueTypes: ["string"],
};

function install(keys: string[], ttl = -1): void {
  installFetch((url, init) => {
    const method = init?.method ?? "GET";
    const body = init?.body ? JSON.parse(String(init.body)) : null;
    calls.push({ url, method, body });
    const params = new URL(url, "http://h").searchParams;
    if (url.includes("kv.list"))
      return { body: { items: keys.map((key) => ({ key })), nextCursor: "" } };
    if (url.includes("kv.read"))
      return {
        body: { key: params.get("p.key"), type: "string", value: "old", ttl },
      };
    if (url.includes("kv.write") && writeStatus !== 200 && !body?.force)
      return {
        status: writeStatus,
        body: { error: "conflict: the key changed since it was loaded" },
      };
    if (url.includes("kv.rename") || url.includes("kv.copy"))
      return { body: { ok: true, key: body?.to } };
    return { body: { ok: true } };
  });
}

function mountPanel() {
  return mount(KVPanel, {
    attachTo: document.body,
    props: { connectionId: "c1", source: { routeId: "kv.list" }, config },
    global: { stubs: { AppIcon: true } },
  });
}

function bodyButton(label: string): HTMLButtonElement | undefined {
  return [...document.body.querySelectorAll("button")].find(
    (b) => b.textContent?.trim() === label,
  );
}

function menuItem(label: string): HTMLElement | undefined {
  return [
    ...document.body.querySelectorAll<HTMLElement>('[role="menuitem"]'),
  ].find((el) => el.textContent?.includes(label));
}

beforeEach(() => {
  setActivePinia(createPinia());
  seedConnection();
  calls.length = 0;
  writeStatus = 200;
});
afterEach(() => {
  document.body.innerHTML = "";
  vi.unstubAllGlobals();
});

describe("KVPanel tooling", () => {
  it("lists keys in natural order", async () => {
    install(["user:10", "user:2", "user:1"]);
    const w = mountPanel();
    await flushPromises();
    const rows = w.findAll("tbody tr").map((r) => r.text());
    expect(rows.map((r) => r.replace(/\s.*$/, ""))).toEqual([
      "user:1",
      "user:2",
      "user:10",
    ]);
    w.unmount();
  });

  it("sends the loaded value with a save and resolves a conflict by overwriting", async () => {
    install(["k"]);
    writeStatus = 409;
    const w = mountPanel();
    await flushPromises();
    const panel = w.vm as unknown as {
      $: { setupState: { editor: string } };
    };
    panel.$.setupState.editor = "mine";
    await flushPromises();
    await w
      .findAll("button")
      .find((b) => b.text() === "Save")!
      .trigger("click");
    await flushPromises();

    const first = calls.find((c) => c.url.includes("kv.write"))!;
    expect(first.body).toMatchObject({
      value: "mine",
      original: { type: "string", value: "old" },
    });
    expect(first.body?.force).toBeUndefined();
    expect(document.body.textContent).toContain(
      "This key changed since you opened it",
    );

    bodyButton("Overwrite")!.click();
    await flushPromises();
    const forced = calls.filter((c) => c.url.includes("kv.write")).at(-1)!;
    expect(forced.body?.force).toBe(true);
    expect(
      (
        w.vm as unknown as {
          $: { setupState: { writes: { conflictOpen: { value: boolean } } } };
        }
      ).$.setupState.writes.conflictOpen.value,
    ).toBe(false);
    w.unmount();
  });

  it("reloads the current value from the conflict dialog", async () => {
    install(["k"]);
    writeStatus = 409;
    const w = mountPanel();
    await flushPromises();
    const panel = w.vm as unknown as { $: { setupState: { editor: string } } };
    panel.$.setupState.editor = "mine";
    await flushPromises();
    await w
      .findAll("button")
      .find((b) => b.text() === "Save")!
      .trigger("click");
    await flushPromises();
    const reads = calls.filter((c) => c.url.includes("kv.read")).length;

    bodyButton("Reload")!.click();
    await flushPromises();
    expect(calls.filter((c) => c.url.includes("kv.read")).length).toBe(
      reads + 1,
    );
    expect(panel.$.setupState.editor).toBe("old");
    w.unmount();
  });

  it("sets an expiry from the key menu", async () => {
    install(["k"], -1);
    const w = mountPanel();
    await flushPromises();
    expect(w.text()).toContain("no expiry");

    await w.get('button[aria-label="Key actions"]').trigger("click");
    await flushPromises();
    menuItem("Set expiry")!.querySelector<HTMLElement>("a,div")!.click();
    await flushPromises();
    (document.body.querySelector("#ttl-expire") as HTMLInputElement).click();
    await flushPromises();
    bodyButton("Apply")!.click();
    await flushPromises();

    const expire = calls.find((c) => c.url.includes("kv.expire"))!;
    expect(expire.method).toBe("PUT");
    expect(expire.url).toContain("p.key=k");
    expect(expire.body).toEqual({ ttl: 3600 });
    w.unmount();
  });

  it("renames a key and opens it under the new name", async () => {
    install(["old"]);
    const w = mountPanel();
    await flushPromises();
    await w.get('button[aria-label="Key actions"]').trigger("click");
    await flushPromises();
    menuItem("Rename")!.querySelector<HTMLElement>("a,div")!.click();
    await flushPromises();
    const input = document.body.querySelector<HTMLInputElement>(
      'input[aria-label="New key name"]',
    )!;
    input.value = "new";
    input.dispatchEvent(new Event("input"));
    await flushPromises();
    bodyButton("Rename")!.click();
    await flushPromises();

    const rename = calls.find((c) => c.url.includes("kv.rename"))!;
    expect(rename.method).toBe("POST");
    expect(rename.body).toEqual({ to: "new" });
    expect(
      calls.filter((c) => c.url.includes("kv.read")).at(-1)!.url,
    ).toContain("p.key=new");
    w.unmount();
  });

  it("disables writes with the reason when the session is read-only", async () => {
    install(["k"]);
    const reason = "This connection is read-only.";
    useConnectionStatusStore().applySession("c1", {
      state: ConnectionSessionState.Connected,
      blockedRoutes: {
        "kv.write": reason,
        "kv.delete": reason,
        "kv.expire": reason,
        "kv.rename": reason,
        "kv.copy": reason,
      },
    } as never);
    const w = mountPanel();
    await flushPromises();

    const named = (label: string) =>
      w.findAll("button").find((b) => b.text() === label);
    expect(named("New")!.attributes("disabled")).toBeDefined();
    expect(named("Delete")!.attributes("disabled")).toBeDefined();
    expect(named("Save")).toBeUndefined();
    expect(w.find('button[aria-label="Key actions"]').exists()).toBe(false);
    expect(w.text()).toContain(reason);
    expect(w.text()).toContain("Read-only");
    w.unmount();
  });
});
