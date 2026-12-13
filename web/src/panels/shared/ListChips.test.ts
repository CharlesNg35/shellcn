import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import PrimeVue from "primevue/config";
import { primeVuePassthrough } from "@/primevue/preset";
import ListChips from "./ListChips.vue";

function mountChips(props: { items: string[]; max?: number }) {
  return mount(ListChips, {
    props,
    global: {
      plugins: [[PrimeVue, { unstyled: true, pt: primeVuePassthrough }]],
    },
  });
}

const long = "registry.example.com/team/very-long-image-name:2024-12-13";

describe("ListChips", () => {
  it("shows every item in full, wrapping, without a limit", () => {
    const w = mountChips({ items: ["a", long] });
    const labels = w.findAll("[data-pc-section='label']");
    expect(labels.map((l) => l.text())).toEqual(["a", long]);
    for (const label of labels) {
      expect(label.classes()).not.toContain("truncate");
      expect(label.classes()).toContain("whitespace-normal");
    }
    expect(w.text()).not.toContain("more");
  });

  it("names the folded items to assistive technology, not just +N", () => {
    const w = mountChips({ items: ["a", "b", "c", "d"], max: 2 });
    expect(w.find("[aria-hidden='true']").text()).toBe("+2");
    expect(w.find(".sr-only").text()).toBe("2 more: c, d");
  });
});
