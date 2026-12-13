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
    mount(PaletteActionRunner, { attachTo: document.body });
    usePaletteActionStore().request("c1", action({}));
    await flushPromises();
    expect(
      calls.some(
        (c) => c.method === "POST" && c.url.includes("/connections/c1/"),
      ),
    ).toBe(true);
  });

  it("asks before running an action that needs confirmation", async () => {
    mount(PaletteActionRunner, { attachTo: document.body });
    usePaletteActionStore().request(
      "c1",
      action({ requiresConfirm: true, risk: RiskLevel.Destructive }),
    );
    await flushPromises();
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(0);
    expect(document.body.textContent).toContain("Refresh cache");
  });
});
