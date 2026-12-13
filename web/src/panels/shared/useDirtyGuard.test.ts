import { afterEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h } from "vue";
import { flushPromises, mount } from "@vue/test-utils";
import PrimeVue from "primevue/config";
import ConfirmationService from "primevue/confirmationservice";
import ConfirmDialog from "primevue/confirmdialog";
import { useDirtyGuard } from "./useDirtyGuard";

function bodyButton(text: string): HTMLButtonElement | undefined {
  return [...document.body.querySelectorAll("button")].find(
    (b) => b.textContent?.trim() === text,
  );
}

function mountGuard() {
  let guard: ReturnType<typeof useDirtyGuard> | undefined;
  const Host = defineComponent({
    setup() {
      guard = useDirtyGuard({ isDirty: () => true });
      return () => h("div", [h(ConfirmDialog)]);
    },
  });
  const w = mount(Host, {
    attachTo: document.body,
    global: { plugins: [[PrimeVue, { unstyled: true }], ConfirmationService] },
  });
  return { w, guard: guard! };
}

describe("useDirtyGuard", () => {
  afterEach(() => {
    document.body.innerHTML = "";
  });

  it("puts the safe choice first: Keep editing takes focus, not Discard", async () => {
    const { w, guard } = mountGuard();
    void guard.confirmBeforeDiscard(vi.fn());
    await flushPromises();

    expect(bodyButton("Keep editing")?.hasAttribute("autofocus")).toBe(true);
    expect(bodyButton("Discard changes")?.hasAttribute("autofocus")).toBe(
      false,
    );
    w.unmount();
  });

  it("keeps the form when the confirm is dismissed", async () => {
    const { w, guard } = mountGuard();
    const discard = vi.fn();
    const outcome = guard.confirmBeforeDiscard(discard);
    await flushPromises();

    document.dispatchEvent(
      new KeyboardEvent("keydown", { key: "Escape", code: "Escape" }),
    );
    await expect(outcome).resolves.toBe(false);
    expect(discard).not.toHaveBeenCalled();
    w.unmount();
  });
});
