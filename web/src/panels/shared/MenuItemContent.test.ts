import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import MenuItemContent from "./MenuItemContent.vue";

describe("MenuItemContent", () => {
  it("separates a shown shortcut from the label in the item's name", () => {
    const w = mount(MenuItemContent, {
      props: { item: { label: "Rename", shortcut: "F2" }, action: {} },
    });
    expect(w.text().replace(/\s+/g, " ")).toBe("Rename, F2");
    expect(w.get(".sr-only").text()).toBe(",");
    expect(w.get("kbd").text()).toBe("F2");
  });

  it("adds no separator without a shortcut", () => {
    const w = mount(MenuItemContent, {
      props: { item: { label: "Open" }, action: {} },
    });
    expect(w.find(".sr-only").exists()).toBe(false);
  });
});
