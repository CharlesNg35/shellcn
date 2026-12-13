import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import FormField from "./FormField.vue";
import SchemaForm from "./SchemaForm.vue";
import FieldProbe from "./FieldProbe.vue";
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

describe("FormField admin-only settings", () => {
  const roots: Field = {
    key: "compose_roots",
    label: "Compose project roots",
    type: "textarea",
    adminOnly: true,
    help: "Host folders.",
  };
  const schema = { groups: [{ name: "Compose", fields: [roots] }] };

  it("shows an admin-only setting read-only to a non-administrator", () => {
    const w = mount(SchemaForm, {
      props: {
        schema,
        modelValue: { compose_roots: "/srv" },
        adminOnlyLocked: true,
      },
      attachTo: document.body,
    });
    const area = w.get("textarea");
    const note = w.get('[data-test="admin-only"]');
    expect(area.attributes("readonly")).toBeDefined();
    expect(note.text()).toBe("Only an administrator can change this setting.");
    expect(area.attributes("aria-describedby")).toContain(
      note.attributes("id"),
    );
    w.unmount();
  });

  it("leaves it editable for an administrator", () => {
    const w = mount(SchemaForm, {
      props: { schema, modelValue: {}, adminOnlyLocked: false },
      attachTo: document.body,
    });
    expect(w.get("textarea").attributes("readonly")).toBeUndefined();
    expect(w.find('[data-test="admin-only"]').exists()).toBe(false);
    w.unmount();
  });

  it("offers an admin-only field's probe only to an administrator", () => {
    const pins: Field = {
      key: "compose_root_pins",
      label: "Root pins",
      type: "textarea",
      adminOnly: true,
      probe: { label: "Pin roots", requires: ["compose_roots"] },
    };
    const withProbe = {
      groups: [{ name: "Compose", fields: [roots, pins] }],
    };
    for (const locked of [true, false]) {
      const w = mount(SchemaForm, {
        props: {
          schema: withProbe,
          modelValue: { compose_roots: "/srv" },
          protocol: "docker",
          adminOnlyLocked: locked,
        },
        attachTo: document.body,
      });
      expect(w.findComponent(FieldProbe).exists()).toBe(!locked);
      w.unmount();
    }
  });
});
