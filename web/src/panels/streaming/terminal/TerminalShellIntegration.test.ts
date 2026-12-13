import { describe, expect, it } from "vitest";
import { nextTick } from "vue";
import { mount } from "@vue/test-utils";
import PrimeVue from "primevue/config";
import ToastService from "primevue/toastservice";
import TerminalShellIntegration from "./TerminalShellIntegration.vue";
import { SHELL_INTEGRATION } from "./osc7";

describe("TerminalShellIntegration", () => {
  it("shows the exact line and types it only once confirmed", async () => {
    const w = mount(TerminalShellIntegration, {
      attachTo: document.body,
      global: { plugins: [PrimeVue, ToastService] },
    });
    await w.get('[data-test="shell-integration-now"]').trigger("click");
    expect(w.emitted("setUp")).toBeUndefined();
    expect(w.get('[data-test="shell-integration-line"]').text()).toBe(
      SHELL_INTEGRATION.trim(),
    );
    expect(w.text()).toContain("keeps it out of history only if");
    await nextTick();
    expect(document.activeElement).toBe(
      w.get('[data-test="shell-integration-send"]').element,
    );

    await w.get('[data-test="shell-integration-send"]').trigger("click");
    expect(w.emitted("setUp")).toHaveLength(1);
    expect(w.get('[data-test="shell-integration-review"]').isVisible()).toBe(
      false,
    );
  });
});
