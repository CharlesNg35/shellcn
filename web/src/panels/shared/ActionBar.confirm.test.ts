import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import ToastEventBus from "primevue/toasteventbus";
import { mount, flushPromises } from "@vue/test-utils";
import { setActivePinia, createPinia } from "pinia";
import { installFetch } from "@/test/fetchMock";
import { CONFIRM_HEADER } from "@/api/dataSource";
import ActionBar from "./ActionBar.vue";
import { RiskLevel, type Action } from "@/types/projection";

// A gateway stand-in: a critical call is held (428) until it carries the
// phrase derived from the call itself (its p.name, or the count of its ids),
// and the 428 says what that phrase is and what will run.
let sent: (string | null)[] = [];
function gateway(url: string, init?: RequestInit) {
  const typed = new Headers(init?.headers).get(CONFIRM_HEADER);
  sent.push(typed);
  const ids = init?.body
    ? (JSON.parse(String(init.body)).ids as string[])
    : undefined;
  const name = new URL(url, "http://x").searchParams.get("p.name") ?? "";
  const expected =
    ids && ids.length > 1 ? String(ids.length) : (ids?.[0] ?? name);
  if (typed && decodeURIComponent(typed) === expected)
    return { body: { ok: true, done: ids ?? [name], skipped: [] } };
  return {
    status: 428,
    body: {
      error: `confirmation required: Remove volume is critical; confirm it by typing ${expected}`,
      confirmation: {
        expected,
        action: "Remove volume",
        targets: ids ?? [name],
        count: ids && ids.length > 1 ? ids.length : undefined,
        context: ids
          ? undefined
          : [
              { name: "pool", value: "fast" },
              { name: "name", value: name, target: "param" },
            ],
      },
    },
  };
}

beforeEach(() => {
  setActivePinia(createPinia());
  sent = [];
  installFetch(gateway);
});
afterEach(() => vi.unstubAllGlobals());

function dialogButton(text: string): HTMLButtonElement | undefined {
  return [...document.body.querySelectorAll('[role="dialog"] button')].find(
    (b) => b.textContent?.trim() === text,
  ) as HTMLButtonElement | undefined;
}

async function type(value: string): Promise<void> {
  const input = document.body.querySelector(
    '[role="dialog"] input',
  ) as HTMLInputElement;
  input.value = value;
  input.dispatchEvent(new Event("input"));
  await flushPromises();
}

const remove: Action = {
  id: "remove",
  label: "Remove volume",
  routeId: "v.volume.remove",
  method: "DELETE",
  params: { name: "${record.name}" },
  risk: RiskLevel.Destructive,
  requiresConfirm: true,
  critical: true,
  bulk: true,
  target: "${record.name}",
  noun: { one: "volume", other: "volumes" },
};

describe("a critical action confirms with the gateway's phrase", () => {
  it("never sends a phrase of its own and types the one the gateway names", async () => {
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [remove],
        records: [{ name: "sales ü" }],
      },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    expect(sent).toEqual([null]);
    expect(document.body.textContent).toContain("sales ü");
    const context = document.body.querySelector(
      '[role="dialog"] p[id$="-context"]',
    );
    expect(context?.textContent?.replace(/\s+/g, " ").trim()).toBe(
      "Affects pool fast · name sales ü",
    );
    expect(dialogButton("Remove volume")!.disabled).toBe(true);

    for (const wrong of ["x", "\u200b", "Sales ü", "sales"]) {
      await type(wrong);
      expect(dialogButton("Remove volume")!.disabled).toBe(true);
    }
    const toasts: { severity?: string }[] = [];
    const onAdd = (m: unknown) => toasts.push(m as { severity?: string });
    ToastEventBus.on("add", onAdd);
    await type("sales ü");
    dialogButton("Remove volume")!.click();
    await flushPromises();
    ToastEventBus.off("add", onAdd);
    expect(sent).toEqual([null, encodeURIComponent("sales ü")]);
    expect(toasts.at(-1)?.severity).toBe("success");
    w.unmount();
  });

  it("keeps the action's confirm note on the held prompt", async () => {
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [
          {
            ...remove,
            confirmNotes: [
              { when: { allOf: [] }, text: "Its snapshots go with it." },
            ],
          },
        ],
        records: [{ name: "sales" }],
      },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    expect(sent).toEqual([null]);
    expect(
      document.body.querySelector('[role="dialog"]')!.textContent,
    ).toContain("Its snapshots go with it. This cannot be undone.");
    w.unmount();
  });

  it("asks a held selection for its count and sends each target its own phrase", async () => {
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [remove],
        records: [{ name: "a" }, { name: "b" }, { name: "c" }],
      },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    expect(sent).toEqual([null, null, null]);
    const dialog = document.body.querySelector('[role="dialog"]')!;
    for (const name of ["a", "b", "c"])
      expect(dialog.textContent).toContain(name);

    await type("3");
    dialogButton("Remove volume")!.click();
    await flushPromises();
    expect(sent.slice(3).sort()).toEqual(["a", "b", "c"]);
    w.unmount();
  });

  it("confirms a previewed prune with the count the gateway asks for", async () => {
    installFetch((url, init) => {
      if (url.includes("v.prunable"))
        return {
          body: {
            items: [
              { id: "v1", name: "cache" },
              { id: "v2", name: "scratch" },
            ],
            total: 2,
          },
        };
      return gateway(url, init);
    });
    const prune: Action = {
      id: "prune",
      label: "Prune unused",
      routeId: "v.prune",
      method: "POST",
      risk: RiskLevel.Destructive,
      critical: true,
      requiresConfirm: true,
      noun: { one: "volume", other: "volumes" },
      verb: "Delete",
      preview: { source: { routeId: "v.prunable" }, done: "deleted" },
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: { connectionId: "c1", actions: [prune] },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    dialogButton("Delete 2 volumes")!.click();
    await flushPromises();
    expect(sent).toEqual([null]);
    expect(document.body.textContent).toContain(
      "Enter the number of targets: 2.",
    );
    expect(document.body.textContent).not.toContain("volumes listed");
    await type("2");
    dialogButton("Delete 2 volumes")!.click();
    await flushPromises();
    expect(sent).toEqual([null, "2"]);
    w.unmount();
  });

  it("names a target the gateway asks for by id, while the phrase stays the id", async () => {
    installFetch((_url, init) => {
      const typed = new Headers(init?.headers).get(CONFIRM_HEADER);
      sent.push(typed);
      if (typed === "104") return { body: { ok: true } };
      return {
        status: 428,
        body: {
          error: "confirmation required",
          confirmation: {
            expected: "104",
            action: "Destroy",
            targets: ["104"],
            context: [
              { name: "node", value: "pve" },
              { name: "vmid", value: "104", target: "param" },
            ],
          },
        },
      };
    });
    const destroy: Action = {
      id: "destroy",
      label: "Destroy",
      routeId: "g.destroy",
      method: "DELETE",
      params: { node: "pve", vmid: "104" },
      risk: RiskLevel.Destructive,
      requiresConfirm: true,
      critical: true,
    };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [destroy],
        resource: { kind: "qemu", name: "web-prod", uid: "104" },
      },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    const context = document.body.querySelector(
      '[role="dialog"] p[id$="-context"]',
    );
    expect(context?.textContent?.replace(/\s+/g, " ").trim()).toBe(
      "Affects node pve · vmid 104 (web-prod)",
    );
    await type("web-prod");
    expect(dialogButton("Destroy")!.disabled).toBe(true);
    await type("104");
    dialogButton("Destroy")!.click();
    await flushPromises();
    expect(sent).toEqual([null, "104"]);
    w.unmount();
  });

  function holdWith(
    expected: string,
    context: { name: string; value: string; target?: string }[],
  ) {
    installFetch((_url, init) => {
      const typed = new Headers(init?.headers).get(CONFIRM_HEADER);
      sent.push(typed);
      if (typed === expected) return { body: { ok: true } };
      return {
        status: 428,
        body: {
          error: "confirmation required",
          confirmation: {
            expected,
            action: "Restore",
            targets: [expected],
            context,
          },
        },
      };
    });
  }

  async function heldContext(action: Action, props: Record<string, unknown>) {
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: { connectionId: "c1", actions: [action], ...props },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    const text = document.body
      .querySelector('[role="dialog"] p[id$="-context"]')
      ?.textContent?.replace(/\s+/g, " ")
      .trim();
    return { w, text };
  }

  const restore: Action = {
    id: "restore",
    label: "Restore",
    routeId: "g.restore",
    method: "POST",
    params: { node: "pve", archive: "vzdump-qemu-104.vma.zst" },
    risk: RiskLevel.Destructive,
    requiresConfirm: true,
    critical: true,
  };
  const archive = {
    resource: {
      kind: "backup",
      name: "vzdump-qemu-104.vma.zst",
      uid: "local:backup/vzdump-qemu-104.vma.zst",
    },
  };

  it("never names a target parameter after a row it is not", async () => {
    holdWith("pve", [
      { name: "node", value: "pve", target: "param" },
      { name: "vmid", value: "104" },
    ]);
    const { w, text } = await heldContext(restore, archive);
    expect(text).toBe("Affects node pve · vmid 104");
    w.unmount();
  });

  it("never names a field target, nor an entry that only shares its value", async () => {
    holdWith("104", [
      { name: "node", value: "104" },
      { name: "vmid", value: "104", target: "field" },
    ]);
    const { w, text } = await heldContext(restore, {
      resource: { kind: "qemu", name: "web-prod", uid: "104" },
    });
    expect(text).toBe("Affects node 104 · vmid 104");
    w.unmount();
  });

  it("isolates context values and the phrase from the text around them", async () => {
    holdWith("a\u202eb", [
      { name: "name", value: "a\u202eb", target: "param" },
    ]);
    const { w } = await heldContext(restore, archive);
    const dialog = document.body.querySelector('[role="dialog"]')!;
    const isolated = [...dialog.querySelectorAll("bdi")].map(
      (b) => b.textContent,
    );
    expect(isolated).toEqual(["a\u202eb", "a\u202eb"]);
    w.unmount();
  });

  it("says an action cannot be undone once, when its message already does", async () => {
    holdWith("104", [{ name: "vmid", value: "104", target: "param" }]);
    const { w } = await heldContext(
      { ...restore, confirmText: "Destroy VM 104. This cannot be undone." },
      { resource: { kind: "qemu", name: "web-prod", uid: "104" } },
    );
    const dialog = document.body.querySelector('[role="dialog"]')!;
    expect(dialog.textContent!.split("This cannot be undone.").length - 1).toBe(
      1,
    );
    w.unmount();
  });

  it("says a critical action cannot be undone unless it is reversible, and asks for the phrase either way", async () => {
    for (const [reversible, says] of [
      [false, true],
      [true, false],
    ] as const) {
      holdWith("web", [{ name: "name", value: "web", target: "param" }]);
      const { w } = await heldContext(
        {
          ...restore,
          label: "Roll back",
          reversible,
          confirmNotes: [
            {
              when: { allOf: [] },
              text: "Pods restart where their spec changes.",
            },
          ],
        },
        { resource: { kind: "release", name: "web", uid: "web" } },
      );
      const dialog = document.body.querySelector('[role="dialog"]')!;
      expect(dialog.textContent).toContain(
        "Pods restart where their spec changes.",
      );
      expect(dialog.textContent!.includes("This cannot be undone.")).toBe(says);
      expect(dialogButton("Roll back")!.disabled).toBe(true);
      await type("web");
      expect(dialogButton("Roll back")!.disabled).toBe(false);
      w.unmount();
    }
  });
});
