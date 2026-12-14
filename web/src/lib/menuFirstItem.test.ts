import { afterEach, describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import { nextTick } from "vue";
import Menu from "primevue/menu";
import { focusFirstMenuItem } from "./menuFirstItem";

describe("focusFirstMenuItem", () => {
  afterEach(() => {
    document.body.innerHTML = "";
  });

  it("makes the first item of a PrimeVue popup menu the active one", async () => {
    const button = document.createElement("button");
    document.body.append(button);
    const w = mount(Menu, {
      attachTo: document.body,
      props: {
        popup: true,
        model: [{ label: "Sort ascending" }, { label: "Hide column" }],
      },
    });
    (w.vm as unknown as { show(e: Event): void }).show({
      currentTarget: button,
    } as unknown as Event);
    await nextTick();
    await nextTick();
    const list = document.querySelector<HTMLElement>('[role="menu"]')!;
    expect(list).not.toBeNull();
    list.dispatchEvent(new FocusEvent("focus"));
    await nextTick();
    expect(list.getAttribute("aria-activedescendant")).toBeFalsy();

    focusFirstMenuItem(list);
    await nextTick();
    const first = document.querySelector('[role="menuitem"]')!;
    expect(list.getAttribute("aria-activedescendant")).toBe(first.id);
    expect(first.getAttribute("data-p-focused")).toBe("true");
    w.unmount();
  });
});
