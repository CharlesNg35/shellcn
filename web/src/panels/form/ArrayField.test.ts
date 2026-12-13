import { describe, it, expect } from "vitest";
import { mount } from "@vue/test-utils";
import ArrayField from "./ArrayField.vue";
import type { Field } from "@/types/projection";
import { labelledByName } from "@/test/accname";

const objectItem: Field = {
  key: "columns",
  label: "Columns",
  type: "array",
  itemLabel: "Column",
  item: {
    key: "col",
    label: "Column",
    type: "object",
    fields: [
      { key: "name", label: "Name", type: "text" },
      { key: "nullable", label: "Nullable", type: "toggle", default: false },
    ],
  },
};

function addBtn(w: ReturnType<typeof mount>) {
  return w.findAll("button").find((b) => b.text().includes("Add column"));
}

describe("ArrayField", () => {
  it("appends a default-seeded row on add", async () => {
    const w = mount(ArrayField, {
      props: { path: "f", field: objectItem, modelValue: [] },
    });
    await addBtn(w)!.trigger("click");
    const emitted = w.emitted("update:modelValue")?.at(-1)?.[0];
    expect(emitted).toEqual([{ nullable: false }]);
  });

  it("removes a row by index", async () => {
    const w = mount(ArrayField, {
      props: {
        path: "f",
        field: objectItem,
        modelValue: [{ name: "a" }, { name: "b" }],
      },
    });
    const remove = w
      .findAll("button")
      .find((b) => b.attributes("aria-label") === "Remove Column 1")!;
    await remove.trigger("click");
    expect(w.emitted("update:modelValue")?.at(-1)?.[0]).toEqual([
      { name: "b" },
    ]);
  });

  it("disables remove at minItems and add at maxItems", async () => {
    const bounded: Field = { ...objectItem, minItems: 1, maxItems: 2 };
    const w = mount(ArrayField, {
      props: {
        path: "f",
        field: bounded,
        modelValue: [{ name: "a" }, { name: "b" }],
      },
    });
    expect((addBtn(w)!.element as HTMLButtonElement).disabled).toBe(true);
    const remove = w
      .findAll("button")
      .find((b) => b.attributes("aria-label") === "Remove Column 1")!;
    expect((remove.element as HTMLButtonElement).disabled).toBe(false);
  });

  it("updates a row's sub-field value", async () => {
    const w = mount(ArrayField, {
      props: { path: "f", field: objectItem, modelValue: [{ name: "" }] },
    });
    await w.find('input[type="text"]').setValue("id");
    expect(w.emitted("update:modelValue")?.at(-1)?.[0]).toEqual([
      { name: "id" },
    ]);
  });
});

describe("ArrayField table layout", () => {
  const table: Field = { ...objectItem, layout: "table" };

  it("draws one labelled row per item with its fields in columns", async () => {
    const w = mount(ArrayField, {
      attachTo: document.body,
      props: {
        path: "columns",
        field: table,
        modelValue: [{ name: "id" }, { name: "email", nullable: true }],
      },
    });
    const rows = w.findAll('[data-test="array-table-row"]');
    expect(rows.map((r) => r.attributes("aria-label"))).toEqual([
      "Column 1",
      "Column 2",
    ]);
    // Every control keeps an accessible name although the header carries
    // the visible label.
    for (const input of w.findAll("input")) {
      const id = input.attributes("id");
      const labelled = id
        ? document.querySelector(`label[for="${id}"]`)
        : document.getElementById(input.attributes("aria-labelledby") ?? "");
      expect(
        labelled?.textContent?.trim() || input.attributes("aria-label"),
      ).toBeTruthy();
    }
    const names = w.findAll("input").map((input) => {
      const id = input.attributes("id");
      const label = id ? document.querySelector(`label[for="${id}"]`) : null;
      return label?.textContent?.replace(/\s+/g, " ").trim();
    });
    expect(names).toEqual([
      "Name, column 1",
      "Nullable, column 1",
      "Name, column 2",
      "Nullable, column 2",
    ]);
    await rows[1].find("input[type=text], input:not([type])").setValue("mail");
    expect(w.emitted("update:modelValue")?.at(-1)?.[0]).toEqual([
      { name: "id" },
      { name: "mail", nullable: true },
    ]);
    w.unmount();
  });

  it("names each row's suggestions button after its column and row", () => {
    const typed: Field = {
      ...table,
      item: {
        ...table.item!,
        fields: [{ key: "type", label: "Type", type: "autocomplete" }],
      },
    };
    const w = mount(ArrayField, {
      attachTo: document.body,
      props: { path: "columns", field: typed, modelValue: [{}, {}] },
    });
    const names = w
      .findAll('[data-pc-section="dropdown"]')
      .map((b) => labelledByName(b.element));
    expect(names).toEqual([
      "Show suggestions for Type, column 1",
      "Show suggestions for Type, column 2",
    ]);
    w.unmount();
  });

  it("keeps the stacked form for items without the hint", () => {
    const w = mount(ArrayField, {
      props: { path: "f", field: objectItem, modelValue: [{ name: "a" }] },
    });
    expect(w.find('[data-test="array-table-row"]').exists()).toBe(false);
  });

  it("names the add button in sentence case and keeps acronyms", () => {
    const ssh: Field = { ...objectItem, itemLabel: "SSH key" };
    const w = mount(ArrayField, {
      props: { path: "f", field: ssh, modelValue: [] },
    });
    expect(w.text()).toContain("Add SSH key");
  });
});
