import { describe, it, expect, beforeEach, afterEach } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { setActivePinia, createPinia } from "pinia";
import { installFetch } from "@/test/fetchMock";
import { RiskLevel, type Action } from "@/types/projection";
import { usePaletteActionStore } from "@/stores/paletteAction";
import PaletteActionRunner from "./PaletteActionRunner.vue";

let calls: { url: string; method?: string }[] = [];

beforeEach(() => {
  setActivePinia(createPinia());
  calls = [];
  installFetch((url, init) => {
    calls.push({ url, method: init?.method });
    return { body: { ok: true } };
  });
});
afterEach(() => {
  document.body.innerHTML = "";
});

const action = (patch: Partial<Action>): Action => ({
  id: "refresh",
  label: "Refresh cache",
  routeId: "demo.refresh",
  method: "POST",
  risk: RiskLevel.Write,
  requiresConfirm: false,
  ...patch,
});

describe("PaletteActionRunner", () => {
  it("runs a plain header action through the shared runner", async () => {
    mount(PaletteActionRunner, {
      props: { connectionId: "c1" },
      attachTo: document.body,
    });
    usePaletteActionStore().request("c1", action({}));
    await flushPromises();
    expect(
      calls.some(
        (c) => c.method === "POST" && c.url.includes("/connections/c1/"),
      ),
    ).toBe(true);
  });

  it("asks before running an action that needs confirmation", async () => {
    mount(PaletteActionRunner, {
      props: { connectionId: "c1" },
      attachTo: document.body,
    });
    usePaletteActionStore().request(
      "c1",
      action({ requiresConfirm: true, risk: RiskLevel.Destructive }),
    );
    await flushPromises();
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(0);
    expect(document.body.textContent).toContain("Refresh cache");
  });

  it("hands a finished action to the workspace for its success effects", async () => {
    const wrapper = mount(PaletteActionRunner, {
      props: { connectionId: "c1" },
      attachTo: document.body,
    });
    usePaletteActionStore().request(
      "c1",
      action({ onSuccess: { selectTab: "logs" } }),
    );
    await flushPromises();
    expect(wrapper.emitted("done")?.[0]?.[0]).toMatchObject({ id: "refresh" });
  });

  it("ignores actions requested for another connection", async () => {
    mount(PaletteActionRunner, {
      props: { connectionId: "c1" },
      attachTo: document.body,
    });
    usePaletteActionStore().request("c2", action({}));
    await flushPromises();
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(0);
  });

  it("never replays a handled action when the workspace mounts again", async () => {
    const first = mount(PaletteActionRunner, {
      props: { connectionId: "c1" },
      attachTo: document.body,
    });
    usePaletteActionStore().request("c1", action({}));
    await flushPromises();
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(1);
    first.unmount();

    mount(PaletteActionRunner, {
      props: { connectionId: "c1" },
      attachTo: document.body,
    });
    await flushPromises();
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(1);
    expect(usePaletteActionStore().pending).toBeNull();
  });

  it("does not reopen a cancelled confirmation on remount", async () => {
    const first = mount(PaletteActionRunner, {
      props: { connectionId: "c1" },
      attachTo: document.body,
    });
    usePaletteActionStore().request(
      "c1",
      action({ requiresConfirm: true, risk: RiskLevel.Destructive }),
    );
    await flushPromises();
    expect(document.body.textContent).toContain("Refresh cache");
    first.unmount();
    document.body.innerHTML = "";

    mount(PaletteActionRunner, {
      props: { connectionId: "c1" },
      attachTo: document.body,
    });
    await flushPromises();
    expect(document.body.textContent).not.toContain("Refresh cache");
  });
});
