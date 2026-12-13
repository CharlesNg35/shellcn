import { describe, it, expect } from "vitest";
import { nextTick } from "vue";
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

  describe("reordering", () => {
    function mountTable(names: string[]) {
      const w = mount(ArrayField, {
        attachTo: document.body,
        props: {
          path: "columns",
          field: table,
          modelValue: names.map((name) => ({ name })),
          "onUpdate:modelValue": (v: unknown[]) =>
            w.setProps({ modelValue: v }),
        },
      });
      return w;
    }
    const button = (w: ReturnType<typeof mount>, label: string) =>
      w.find(`button[aria-label="${label}"]`);
    const order = (w: ReturnType<typeof mountTable>) =>
      (w.props("modelValue") as { name: string }[]).map((r) => r.name);
    const settle = async () => {
      await nextTick();
      await nextTick();
    };

    it("moves a row with its row actions and disables the ends", async () => {
      const w = mountTable(["id", "email", "created"]);
      expect(
        button(w, "Move Column 1 up").attributes("disabled"),
      ).toBeDefined();
      expect(
        button(w, "Move Column 3 down").attributes("disabled"),
      ).toBeDefined();
      await button(w, "Move Column 1 down").trigger("click");
      await settle();
      expect(order(w)).toEqual(["email", "id", "created"]);
      expect(document.activeElement?.getAttribute("aria-label")).toBe(
        "Move Column 2 down",
      );
      expect(w.find("[aria-live=polite]").text()).toBe(
        "id moved to position 2 of 3.",
      );
      await button(w, "Move Column 3 up").trigger("click");
      await settle();
      expect(order(w)).toEqual(["email", "created", "id"]);
      w.unmount();
    });

    it("names the moved row by its first text field, else by its number", async () => {
      const w = mountTable(["", "email"]);
      const live = () => w.find("[aria-live=polite]").text();
      await button(w, "Move Column 2 up").trigger("click");
      await settle();
      expect(live()).toBe("email moved to position 1 of 2.");
      await button(w, "Move Column 2 up").trigger("click");
      await settle();
      expect(live()).toBe("Column 2 moved to position 1 of 2.");
      w.unmount();
    });

    it("says a row is already first or last instead of doing nothing silently", async () => {
      const w = mountTable(["id", "email"]);
      const live = () => w.find("[aria-live=polite]").text();
      const rows = w.findAll('[data-test="array-table-row"]');
      const first = rows[0].find("input[type=text], input:not([type])");
      await first.trigger("keydown", { key: "ArrowUp", altKey: true });
      await settle();
      expect(live()).toBe("id is already first.");
      expect(order(w)).toEqual(["id", "email"]);
      // Pressing again clears and re-sets the text so it is read again.
      const seen: string[] = [];
      const region = w.find("[aria-live=polite]").element;
      const observer = new MutationObserver(() =>
        seen.push(region.textContent ?? ""),
      );
      observer.observe(region, {
        childList: true,
        characterData: true,
        subtree: true,
      });
      await first.trigger("keydown", { key: "ArrowUp", altKey: true });
      await settle();
      observer.disconnect();
      expect(seen).toEqual(["", "id is already first."]);
      const last = rows[1].find("input[type=text], input:not([type])");
      await last.trigger("keydown", { key: "ArrowDown", altKey: true });
      await settle();
      expect(live()).toBe("email is already last.");
      w.unmount();
    });

    it("hands focus to the other move button when a row reaches an end", async () => {
      const w = mountTable(["id", "email"]);
      await button(w, "Move Column 1 down").trigger("click");
      await settle();
      expect(document.activeElement?.getAttribute("aria-label")).toBe(
        "Move Column 2 up",
      );
      w.unmount();
    });

    it("moves with Alt+Arrow keys and keeps focus in the moved row's cell", async () => {
      const w = mountTable(["id", "email", "created"]);
      const first = w.findAll('[data-test="array-table-row"]')[0];
      const input = first.find("input[type=text], input:not([type])");
      (input.element as HTMLInputElement).focus();
      await input.trigger("keydown", { key: "ArrowDown", altKey: true });
      await settle();
      expect(order(w)).toEqual(["email", "id", "created"]);
      const focused = document.activeElement as HTMLInputElement;
      expect(focused).toBe(input.element);
      expect(focused.value).toBe("id");
      expect(
        focused
          .closest('[data-test="array-table-row"]')
          ?.getAttribute("aria-label"),
      ).toBe("Column 2");
      await input.trigger("keydown", { key: "ArrowUp", altKey: true });
      await settle();
      expect(order(w)).toEqual(["id", "email", "created"]);
      await input.trigger("keydown", { key: "ArrowUp", altKey: true });
      await settle();
      expect(order(w)).toEqual(["id", "email", "created"]);
      w.unmount();
    });

    it("leaves Alt+Arrow to comboboxes and plain arrows to the control", async () => {
      const w = mountTable(["id", "email"]);
      const input = w.find("input[type=text], input:not([type])");
      input.element.setAttribute("role", "combobox");
      await input.trigger("keydown", { key: "ArrowDown", altKey: true });
      input.element.removeAttribute("role");
      await input.trigger("keydown", { key: "ArrowDown" });
      await settle();
      expect(order(w)).toEqual(["id", "email"]);
      w.unmount();
    });
  });
});
