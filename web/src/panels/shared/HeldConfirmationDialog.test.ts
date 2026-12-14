import { describe, it, expect, beforeEach } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { setActivePinia, createPinia } from "pinia";
import HeldConfirmationDialog from "./HeldConfirmationDialog.vue";
import { askForConfirmation, pendingConfirmation } from "./heldConfirmation";

beforeEach(() => setActivePinia(createPinia()));

describe("a request the gateway holds without an action", () => {
  it("says it cannot be undone unless the gateway says it is reversible", async () => {
    for (const [reversible, says] of [
      [undefined, true],
      [true, false],
    ] as const) {
      const w = mount(HeldConfirmationDialog, { attachTo: document.body });
      const answered = askForConfirmation({
        connectionId: "c1",
        routeId: "p.rollback",
        prompt: { expected: "web", action: "Roll back", reversible },
      });
      await flushPromises();
      const dialog = document.body.querySelector('[role="dialog"]')!;
      expect(dialog.textContent).toContain("web");
      expect(dialog.textContent!.includes("This cannot be undone.")).toBe(says);
      pendingConfirmation.value!.answer(null);
      expect(await answered).toBeNull();
      w.unmount();
    }
  });
});
