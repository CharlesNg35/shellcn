import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import PrimeVue from "primevue/config";
import { primeVuePassthrough } from "@/primevue/preset";
import WatchEndedBar from "./WatchEndedBar.vue";

const global = {
  plugins: [[PrimeVue, { unstyled: true, pt: primeVuePassthrough }]] as never,
};

describe("WatchEndedBar", () => {
  it("is absent while the watch runs", () => {
    const w = mount(WatchEndedBar, { props: { reason: null }, global });
    expect(w.find('[data-test="stream-status-label"]').exists()).toBe(false);
  });

  it("says live updates stopped and offers Reconnect", async () => {
    const w = mount(WatchEndedBar, {
      props: { reason: "access revoked" },
      global,
    });
    expect(w.get('[data-test="stream-status-label"]').text()).toBe(
      "Live updates stopped",
    );
    const reconnect = w
      .findAll("button")
      .find((b) => b.text().includes("Reconnect"));
    expect(reconnect).toBeDefined();
    await reconnect!.trigger("click");
    expect(w.emitted("reconnect")).toHaveLength(1);
  });
});
