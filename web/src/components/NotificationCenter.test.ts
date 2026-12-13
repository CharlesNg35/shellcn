import { beforeEach, describe, expect, it } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { defineComponent, h, Teleport, watch } from "vue";
import NotificationCenter from "./NotificationCenter.vue";
import { useNotificationsStore } from "../stores/notifications";

beforeEach(() => {
  setActivePinia(createPinia());
  document.body.innerHTML = "";
});

// jsdom cannot run PrimeVue's focus-trap directive, so the drawer is a plain
// teleported container keeping the visible/hide contract.
const DrawerStub = defineComponent({
  props: { visible: Boolean },
  emits: ["update:visible", "hide"],
  setup(props, { slots, emit }) {
    watch(
      () => props.visible,
      (next) => {
        if (!next) emit("hide");
      },
    );
    return () =>
      props.visible
        ? h(Teleport, { to: "body" }, [
            h("div", { role: "dialog", "data-test": "drawer" }, [
              slots.header?.(),
              slots.default?.(),
            ]),
          ])
        : null;
  },
});

function mountCenter() {
  return mount(NotificationCenter, {
    attachTo: document.body,
    global: { stubs: { Drawer: DrawerStub } },
  });
}

describe("NotificationCenter", () => {
  it("shows the unread count on the toggle", async () => {
    const store = useNotificationsStore();
    const wrapper = mountCenter();
    expect(
      wrapper.find("[data-test='notification-unread-badge']").exists(),
    ).toBe(false);
    store.record({ severity: "error", summary: "Deploy failed" });
    store.record({ severity: "success", summary: "Saved" });
    await flushPromises();
    expect(wrapper.get("[data-test='notification-unread-badge']").text()).toBe(
      "2",
    );
    expect(
      wrapper
        .get("[data-test='notification-center-toggle']")
        .attributes("aria-label"),
    ).toBe("Notifications, 2 unread");
    wrapper.unmount();
  });

  it("lists history newest first in a drawer and marks it read on close", async () => {
    const store = useNotificationsStore();
    store.record({ severity: "success", summary: "First" });
    store.record({ severity: "error", summary: "Second", detail: "why" });
    const wrapper = mountCenter();
    const toggle = wrapper.get("[data-test='notification-center-toggle']");
    await toggle.trigger("click");
    await flushPromises();
    expect(toggle.attributes("aria-expanded")).toBe("true");

    const items = document.querySelectorAll("[data-test='notification-item']");
    expect(items).toHaveLength(2);
    expect(items[0]!.textContent).toContain("Second");
    expect(items[0]!.textContent).toContain("why");
    expect(items[0]!.textContent).toContain("Error:");
    expect(items[0]!.querySelector("time")?.textContent?.trim()).toBe(
      "just now",
    );

    await toggle.trigger("click");
    await flushPromises();
    expect(store.unreadCount).toBe(0);
    wrapper.unmount();
  });

  it("clears history and shows the empty state", async () => {
    const store = useNotificationsStore();
    store.record({ summary: "One" });
    const wrapper = mountCenter();
    await wrapper
      .get("[data-test='notification-center-toggle']")
      .trigger("click");
    await flushPromises();
    (
      document.querySelector("[data-test='notifications-clear']") as HTMLElement
    ).click();
    await flushPromises();
    expect(store.items).toHaveLength(0);
    expect(
      document.querySelector("[data-test='notifications-empty']"),
    ).not.toBeNull();
    wrapper.unmount();
  });
});
