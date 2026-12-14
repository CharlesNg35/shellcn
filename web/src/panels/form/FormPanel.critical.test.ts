import { describe, it, expect, afterEach, beforeEach, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import ToastEventBus from "primevue/toasteventbus";
import { createPinia, setActivePinia } from "pinia";
import { installFetch } from "@/test/fetchMock";
import { seedConnection } from "@/test/seedConnection";
import { CONFIRM_HEADER, setConfirmationHandler } from "@/api/dataSource";
import { askForConfirmation } from "../shared/heldConfirmation";
import HeldConfirmationDialog from "../shared/HeldConfirmationDialog.vue";
import FormPanel from "./FormPanel.vue";

// The gateway holds a critical submit (428) until it carries a confirmation.
let submits: (string | null)[] = [];
let toasts: { summary?: string }[] = [];
const onToast = (m: unknown) => toasts.push(m as { summary?: string });
beforeEach(() => {
  toasts = [];
  ToastEventBus.on("add", onToast);
  setActivePinia(createPinia());
  seedConnection({ name: "prod db" });
  setConfirmationHandler(askForConfirmation);
  submits = [];
  installFetch((url, init) => {
    if (!url.includes("acme.config.wipe")) {
      return {
        body: {
          groups: [
            {
              name: "Basic",
              fields: [{ key: "name", label: "Name", type: "text" }],
            },
          ],
        },
      };
    }
    const confirmation = new Headers(init?.headers).get(CONFIRM_HEADER);
    submits.push(confirmation);
    return confirmation === "orders"
      ? { body: { ok: true } }
      : {
          status: 428,
          body: {
            error:
              "confirmation required: Wipe config is critical; confirm it by typing orders",
            confirmation: {
              expected: "orders",
              action: "Wipe config",
              targets: ["orders"],
            },
          },
        };
  });
});
afterEach(() => {
  ToastEventBus.off("add", onToast);
  setConfirmationHandler(null);
  vi.unstubAllGlobals();
});

function dialogInput(): HTMLInputElement | null {
  return document.body.querySelector('[role="dialog"] input');
}

function dialogButton(text: string): HTMLButtonElement | undefined {
  return [...document.body.querySelectorAll('[role="dialog"] button')].find(
    (b) => b.textContent?.trim() === text,
  ) as HTMLButtonElement | undefined;
}

async function submitForm() {
  const held = mount(HeldConfirmationDialog, { attachTo: document.body });
  const form = mount(FormPanel, {
    attachTo: document.body,
    props: {
      connectionId: "c1",
      source: { routeId: "acme.config" },
      resource: { kind: "db", name: "orders", uid: "orders" },
      config: { submitRouteId: "acme.config.wipe", submitMethod: "POST" },
    },
  });
  await flushPromises();
  await form.get("input").setValue("api");
  await form.get("form").trigger("submit");
  await flushPromises();
  return { held, form };
}

describe("FormPanel submit to a critical route", () => {
  it("confirms the held submit, then succeeds with the typed phrase", async () => {
    const { held, form } = await submitForm();
    expect(submits).toEqual([null]);
    const dialog = document.body.querySelector('[role="dialog"]')!;
    expect(dialog.textContent).toContain("Wipe config on prod db");
    expect(dialog.textContent).toContain("acts on orders");
    expect(dialogButton("Wipe config")!.disabled).toBe(true);

    const typed = dialogInput()!;
    typed.value = "prod db";
    typed.dispatchEvent(new Event("input"));
    await flushPromises();
    expect(dialogButton("Wipe config")!.disabled).toBe(true);
    typed.value = "orders";
    typed.dispatchEvent(new Event("input"));
    await flushPromises();
    dialogButton("Wipe config")!.click();
    await flushPromises();

    expect(submits).toEqual([null, "orders"]);
    expect(toasts.at(-1)?.summary).toBe("Saved");
    form.unmount();
    held.unmount();
  });

  it("does not resend when the confirmation is cancelled", async () => {
    const { held, form } = await submitForm();
    dialogButton("Cancel")!.click();
    await flushPromises();
    expect(submits).toEqual([null]);
    expect(toasts.at(-1)?.summary).toBe("Save failed");
    form.unmount();
    held.unmount();
  });

  it("confirms a save route that is also privileged once, in the gateway's dialog", async () => {
    seedConnection({
      name: "prod db",
      privilegedRoutes: ["acme.config.wipe"],
      criticalRoutes: ["acme.config.wipe"],
    });
    const { held, form } = await submitForm();
    expect(submits).toEqual([null]);
    expect(document.body.querySelectorAll('[role="dialog"]')).toHaveLength(1);
    expect(document.body.textContent).not.toContain("Save orders");

    const typed = dialogInput()!;
    typed.value = "orders";
    typed.dispatchEvent(new Event("input"));
    await flushPromises();
    dialogButton("Wipe config")!.click();
    await flushPromises();
    expect(submits).toEqual([null, "orders"]);
    expect(toasts.at(-1)?.summary).toBe("Saved");
    form.unmount();
    held.unmount();
  });
});
