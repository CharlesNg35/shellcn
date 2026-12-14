import { afterEach, beforeEach, describe, it, expect, vi } from "vitest";
import { mount } from "@vue/test-utils";
import AutoComplete from "primevue/autocomplete";
import PrimeVue from "primevue/config";
import { primeVuePassthrough } from "@/primevue/preset";
import FormField from "./FormField.vue";
import type { Field } from "@/types/projection";
import { labelledByName } from "@/test/accname";
import { installOverlayEscape } from "@/primevue/overlayEscape";

const typeField: Field = {
  key: "type",
  label: "Type",
  type: "autocomplete",
  placeholder: "bigserial",
  options: [
    { label: "bigint", value: "bigint" },
    { label: "text", value: "text" },
    { label: "timestamptz", value: "timestamptz" },
  ],
};

// The list opens after PrimeVue's search delay. On fake time "the delay has
// passed" is exact, so a check that the list stayed shut holds under any load.
const settle = () => vi.advanceTimersByTimeAsync(400);
const tick = () => vi.advanceTimersByTimeAsync(50);

describe("autocomplete field", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("names the suggestions button after its field", () => {
    const w = mount(FormField, {
      attachTo: document.body,
      props: { field: typeField, modelValue: "" },
      global: {
        plugins: [[PrimeVue, { unstyled: true, pt: primeVuePassthrough }]],
      },
    });
    const button = w.find('button[aria-haspopup="listbox"]');
    const name = labelledByName(button.element);
    expect(name).toBe(`Show suggestions for ${typeField.label}`);
    w.unmount();
  });

  it("renders an AutoComplete and allows a free-typed custom value", async () => {
    const w = mount(FormField, {
      props: { field: typeField, modelValue: "" },
    });
    const ac = w.findComponent(AutoComplete);
    expect(ac.exists()).toBe(true);

    await w.find("input").setValue("numeric(10,2)");
    expect(w.emitted("update:modelValue")?.at(-1)?.[0]).toBe("numeric(10,2)");
  });

  it("filters suggestions by query and shows all on an empty query", async () => {
    const w = mount(FormField, {
      props: { field: typeField, modelValue: "" },
    });
    const ac = w.findComponent(AutoComplete);
    ac.vm.$emit("complete", { query: "time" });
    await w.vm.$nextTick();
    expect(ac.props("suggestions")).toEqual(["timestamptz"]);

    ac.vm.$emit("complete", { query: "" });
    await w.vm.$nextTick();
    expect(ac.props("suggestions")).toEqual(["bigint", "text", "timestamptz"]);
  });

  it("keeps suggestions closed once dismissed, until the user types again", async () => {
    const field: Field = {
      key: "vmid",
      label: "VMID",
      type: "autocomplete",
      options: [{ label: "VM 100 (web)", value: "100" }],
    };
    const w = mount(FormField, {
      attachTo: document.body,
      props: {
        field,
        modelValue: "",
        "onUpdate:modelValue": (v: unknown) => w.setProps({ modelValue: v }),
      },
      global: {
        plugins: [[PrimeVue, { unstyled: true, pt: primeVuePassthrough }]],
        stubs: { transition: false },
      },
    });
    const input = w.find("input");
    const listShown = () => document.querySelector('[role="listbox"]') !== null;

    await input.setValue("10");
    await vi.waitFor(() => expect(listShown()).toBe(true));

    await input.setValue("100");
    await input.trigger("keydown", { key: "Escape", code: "Escape" });
    await settle();
    expect(listShown()).toBe(false);

    await input.setValue("10");
    await vi.waitFor(() => expect(listShown()).toBe(true));
    w.unmount();
  });
  it("lets the first Escape reach the dialog once a search has run and the list is closed", async () => {
    const field: Field = {
      key: "type",
      label: "Type",
      type: "autocomplete",
      options: [
        { label: "integer", value: "integer" },
        { label: "text", value: "text" },
      ],
    };
    const w = mount(FormField, {
      attachTo: document.body,
      props: {
        field,
        modelValue: "",
        "onUpdate:modelValue": (v: unknown) => w.setProps({ modelValue: v }),
      },
      global: {
        plugins: [[PrimeVue, { unstyled: true, pt: primeVuePassthrough }]],
        stubs: { transition: false },
      },
    });
    const input = w.find("input");
    const listShown = () => document.querySelector('[role="listbox"]') !== null;
    const reachedDialog = vi.fn();
    document.addEventListener("keydown", reachedDialog);

    for (const text of ["te", "zz"]) {
      await input.setValue(text);
      await settle();
      // Close the list (or its empty state) the way a click elsewhere does.
      document.body.dispatchEvent(new MouseEvent("click", { bubbles: true }));
      await settle();
      expect(listShown()).toBe(false);
      reachedDialog.mockClear();
      await input.trigger("keydown", { key: "Escape", code: "Escape" });
      expect(reachedDialog, `after searching ${text}`).toHaveBeenCalledTimes(1);
    }

    // Emptying the field schedules no search, so Escape is the dialog's too.
    await input.setValue("t");
    await input.setValue("");
    reachedDialog.mockClear();
    await input.trigger("keydown", { key: "Escape", code: "Escape" });
    expect(reachedDialog).toHaveBeenCalledTimes(1);
    document.removeEventListener("keydown", reachedDialog);
    w.unmount();
  });
  it("cancels the pending search on Escape before the list ever opened", async () => {
    const field: Field = {
      key: "vmid",
      label: "VMID",
      type: "autocomplete",
      options: [{ label: "VM 100 (web)", value: "100" }],
    };
    const w = mount(FormField, {
      attachTo: document.body,
      props: {
        field,
        modelValue: "",
        "onUpdate:modelValue": (v: unknown) => w.setProps({ modelValue: v }),
      },
      global: {
        plugins: [[PrimeVue, { unstyled: true, pt: primeVuePassthrough }]],
        stubs: { transition: false },
      },
    });
    const input = w.find("input");
    const listShown = () => document.querySelector('[role="listbox"]') !== null;

    const reachedDialog = vi.fn();
    document.addEventListener("keydown", reachedDialog);

    await input.setValue("1");
    await input.trigger("keydown", { key: "Escape", code: "Escape" });
    await settle();
    expect(listShown()).toBe(false);
    expect(reachedDialog).not.toHaveBeenCalled();

    // With no search pending, Escape is the dialog's again.
    await input.trigger("keydown", { key: "Escape", code: "Escape" });
    expect(reachedDialog).toHaveBeenCalledTimes(1);
    document.removeEventListener("keydown", reachedDialog);
    expect(w.emitted("update:modelValue")?.at(-1)).toEqual(["1"]);

    await input.setValue("10");
    await settle();
    expect(listShown()).toBe(true);
    w.unmount();
  });
  it("claims the Escape that cancels a pending search so the dialog never sees it", async () => {
    const dispose = installOverlayEscape();
    const surface = document.createElement("div");
    surface.setAttribute("data-pc-name", "dialog");
    document.body.appendChild(surface);
    const w = mount(FormField, {
      attachTo: surface,
      props: { field: typeField, modelValue: "" },
      global: {
        plugins: [[PrimeVue, { unstyled: true, pt: primeVuePassthrough }]],
        stubs: { transition: false },
      },
    });
    const reachedDialog = vi.fn();
    document.addEventListener("keydown", reachedDialog);
    try {
      const input = w.find("input");
      await input.setValue("t");
      await input.trigger("keydown", { key: "Escape", code: "Escape" });
      await tick();
      expect(reachedDialog).not.toHaveBeenCalled();

      await input.trigger("keydown", { key: "Escape", code: "Escape" });
      await tick();
      expect(reachedDialog).toHaveBeenCalled();

      reachedDialog.mockClear();
      await input.setValue("   ");
      await settle();
      await input.trigger("keydown", { key: "Escape", code: "Escape" });
      await tick();
      expect(reachedDialog).toHaveBeenCalled();
    } finally {
      document.removeEventListener("keydown", reachedDialog);
      w.unmount();
      surface.remove();
      dispose();
    }
  });
});
