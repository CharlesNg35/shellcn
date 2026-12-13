import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import FormField from "./FormField.vue";
import type { Field } from "@/types/projection";

function mountField(field: Field, error?: string) {
  return mount(FormField, {
    props: { field, modelValue: undefined, error },
    attachTo: document.body,
  });
}

describe("FormField decimal", () => {
  it("emits the exact text of a value a JS number would round", async () => {
    const w = mountField({ key: "id", label: "ID", type: "decimal" });
    const input = w.get("input");
    expect(input.attributes("inputmode")).toBe("decimal");
    await input.setValue("9007199254740993");
    expect(w.emitted("update:modelValue")?.at(-1)).toEqual([
      "9007199254740993",
    ]);
    w.unmount();
  });
});

describe("FormField accessibility", () => {
  it("labels a toggle through its control id", () => {
    const w = mountField(
      { key: "verify_tls", label: "Verify TLS", type: "toggle" },
      "required",
    );
    const input = w.find('input[role="switch"]');
    const id = input.attributes("id")!;
    expect(w.find(`label[for="${id}"]`).exists()).toBe(true);
    expect(input.attributes("aria-describedby")).toBe(`${id}-error`);
    expect(input.attributes("aria-invalid")).toBe("true");
    w.unmount();
  });

  it.each(["number", "stepper"] as const)(
    "describes and flags a %s field on its input",
    (type) => {
      const w = mountField({ key: "port", label: "Port", type }, "required");
      const input = w.find('input[role="spinbutton"]');
      const id = input.attributes("id")!;
      expect(input.attributes("aria-describedby")).toBe(`${id}-error`);
      expect(input.attributes("aria-invalid")).toBe("true");
      expect(input.classes()).toContain("border");
      w.unmount();
    },
  );

  it("gives nested fields unique ids so each label names its own control", () => {
    const w = mount(
      {
        components: { FormField },
        template: `<div>
          <FormField :field="name" model-value="" />
          <FormField :field="columns" :model-value="[{ name: '' }, { name: '' }]" />
        </div>`,
        data: () => ({
          name: { key: "name", label: "Table name", type: "text" },
          columns: {
            key: "columns",
            label: "Columns",
            type: "array",
            itemLabel: "Column",
            item: {
              key: "column",
              type: "object",
              fields: [{ key: "name", label: "Name", type: "text" }],
            },
          },
        }),
      },
      { attachTo: document.body },
    );
    const ids = w.findAll("input").map((i) => i.attributes("id")!);
    expect(ids).toHaveLength(3);
    expect(new Set(ids).size).toBe(3);
    for (const id of ids) {
      expect(w.findAll(`label[for="${id}"]`)).toHaveLength(1);
    }
    w.unmount();
  });

  it("keeps popup ARIA off a password input without a feedback panel", () => {
    const w = mountField({
      key: "password",
      label: "Password",
      type: "password",
    });
    const input = w.find('input[type="password"]');
    expect(input.exists()).toBe(true);
    expect(input.attributes("aria-expanded")).toBeUndefined();
    expect(input.attributes("aria-haspopup")).toBeUndefined();
    w.unmount();
  });
});
