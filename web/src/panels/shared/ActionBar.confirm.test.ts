import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import ToastEventBus from "primevue/toasteventbus";
import { mount, flushPromises } from "@vue/test-utils";
import { setActivePinia, createPinia } from "pinia";
import { installFetch } from "@/test/fetchMock";
import { CONFIRM_HEADER } from "@/api/dataSource";
import ActionBar from "./ActionBar.vue";
import { RiskLevel, type Action } from "@/types/projection";

// Each call records the confirmation it carried; a critical route answers 428
// until one arrives, as the gateway does.
let sent: (string | null)[] = [];
beforeEach(() => {
  setActivePinia(createPinia());
  sent = [];
  installFetch((_url, init) => {
    const confirmation = new Headers(init?.headers).get(CONFIRM_HEADER);
    sent.push(confirmation);
    return confirmation
      ? { body: { ok: true } }
      : {
          status: 428,
          body: {
            error:
              "this operation is critical; confirm it by typing its target",
          },
        };
  });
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
  risk: RiskLevel.Destructive,
  requiresConfirm: true,
  bulk: true,
  target: "${record.name}",
  noun: { one: "volume", other: "volumes" },
};

describe("ActionBar typed confirmation reaches the gateway", () => {
  it("sends what was typed for a critical action", async () => {
    const drop: Action = { ...remove, label: "Drop database", critical: true };
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [drop],
        resource: { kind: "database", name: "sales ü", uid: "sales" },
      },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    await type("sales ü");
    dialogButton("Drop database")!.click();
    await flushPromises();
    expect(sent).toEqual([encodeURIComponent("sales ü")]);
    w.unmount();
  });

  it("asks for the typed name when the gateway holds the call, then retries with it", async () => {
    const w = mount(ActionBar, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        actions: [remove],
        records: [{ name: "data" }],
      },
    });
    await w.find("button").trigger("click");
    await flushPromises();
    dialogButton("Remove volume")!.click();
    await flushPromises();
    expect(sent).toEqual([null]);
    expect(document.body.textContent).toContain("confirm it by typing");
    expect(dialogButton("Remove volume")!.disabled).toBe(true);

    const toasts: { severity?: string }[] = [];
    const onAdd = (m: unknown) => toasts.push(m as { severity?: string });
    ToastEventBus.on("add", onAdd);
    await type("data");
    dialogButton("Remove volume")!.click();
    await flushPromises();
    ToastEventBus.off("add", onAdd);
    expect(sent).toEqual([null, "data"]);
    expect(toasts.at(-1)?.severity).toBe("success");
    w.unmount();
  });

  it("asks a held selection for its count and retries every held target", async () => {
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
    dialogButton("Remove 3 volumes")!.click();
    await flushPromises();
    expect(sent).toEqual([null, null, null]);
    expect(dialogButton("Remove 3 volumes")!.disabled).toBe(true);

    await type("3");
    dialogButton("Remove 3 volumes")!.click();
    await flushPromises();
    expect(sent.slice(3)).toEqual(["3", "3", "3"]);
    w.unmount();
  });

  it("confirms a critical previewed action with the count it listed", async () => {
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
      sent.push(new Headers(init?.headers).get(CONFIRM_HEADER));
      return { body: { ok: true, done: ["cache", "scratch"], skipped: [] } };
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
    await type("2");
    dialogButton("Delete 2 volumes")!.click();
    await flushPromises();
    expect(sent).toEqual(["2"]);
    w.unmount();
  });
});
