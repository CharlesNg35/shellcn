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

describe("FormField accessibility", () => {
  it("labels a toggle through its control id", () => {
    const w = mountField(
      { key: "verify_tls", label: "Verify TLS", type: "toggle" },
      "required",
    );
    const label = w.find('label[for="field-verify_tls"]');
    const input = w.find('input[role="switch"]');
    expect(label.exists()).toBe(true);
    expect(input.attributes("id")).toBe("field-verify_tls");
    expect(input.attributes("aria-describedby")).toBe("field-verify_tls-error");
    expect(input.attributes("aria-invalid")).toBe("true");
    w.unmount();
  });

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
    const ids = w.findAll("input").map((i) => i.attributes("id"));
    expect(ids).toEqual([
      "field-name",
      "field-columns-0-name",
      "field-columns-1-name",
    ]);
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
    const input = w.find("#field-password");
    expect(input.exists()).toBe(true);
    expect(input.attributes("aria-expanded")).toBeUndefined();
    expect(input.attributes("aria-haspopup")).toBeUndefined();
    w.unmount();
  });
});
