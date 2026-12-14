import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { installFetch } from "@/test/fetchMock";
import { RiskLevel, type Action } from "@/types/projection";
import ActionBar from "./ActionBar.vue";
import ShowOnceDialog from "./ShowOnceDialog.vue";
import { closeShowOnce, showOnceResult, takeShowOnce } from "./showOnce";

describe("takeShowOnce", () => {
  it("lifts the secrets out of a copy of the result", () => {
    const result = {
      id: "k1",
      key: { secret: "abc", hint: "ab…" },
      codes: [{ code: "1" }, { code: "2" }],
    };
    const { secrets, rest } = takeShowOnce(result, [
      "key.secret",
      "codes.code",
    ]);
    expect(secrets).toEqual([
      { label: "Secret", value: "abc" },
      { label: "Code", value: "1" },
      { label: "Code", value: "2" },
    ]);
    expect(rest).toEqual({ id: "k1", key: { hint: "ab…" }, codes: [{}, {}] });
    expect(result.key.secret).toBe("abc");
  });

  it("leaves a result without show-once paths as it is", () => {
    const result = { ok: true };
    expect(takeShowOnce(result, [])).toEqual({ secrets: [], rest: result });
  });
});

describe("an action that creates a secret", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    installFetch(() => ({ body: { id: "k1", token: "tok_live_123" } }));
  });
  afterEach(() => {
    closeShowOnce();
    vi.unstubAllGlobals();
  });

  it("shows the secret once and keeps it out of what the host receives", async () => {
    const create: Action = {
      id: "create",
      label: "Create token",
      routeId: "x.token.create",
      method: "POST",
      risk: RiskLevel.Write,
      requiresConfirm: false,
      showOnce: ["token"],
    };
    const dialog = mount(ShowOnceDialog, { attachTo: document.body });
    const bar = mount(ActionBar, {
      attachTo: document.body,
      props: { connectionId: "c1", actions: [create] },
    });
    await bar.find("button").trigger("click");
    await flushPromises();

    const value = document.body.querySelector(
      '[data-test="show-once-value"]',
    ) as HTMLInputElement;
    expect(value.value).toBe("tok_live_123");
    expect(value.readOnly).toBe(true);
    expect(document.body.textContent).toContain("shown only once");
    const done = bar.emitted("done")?.[0]?.[1] as Record<string, unknown>;
    expect(done).toEqual({ id: "k1" });

    const finish = [
      ...document.body.querySelectorAll('[role="dialog"] button'),
    ].find((b) => b.textContent?.trim() === "Done") as HTMLButtonElement;
    finish.click();
    await flushPromises();
    expect(showOnceResult.value).toBeNull();
    bar.unmount();
    dialog.unmount();
  });
});
