import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { defineComponent, h } from "vue";
import { installFetch } from "@/test/fetchMock";
import SchemaForm from "./SchemaForm.vue";
import { rowOption } from "./useFieldOptions";
import type { Field, Schema } from "@/types/projection";

type FormVm = {
  submit: () => void;
  isDirty: () => boolean;
  showErrors: (e: { field: string; path: string; message: string }[]) => void;
};

function one(fields: Field[]): Schema {
  return { groups: [{ name: "G", fields }] };
}

beforeEach(() => {
  installFetch(() => ({ body: { items: [] } }));
});
afterEach(() => vi.unstubAllGlobals());

describe("SchemaForm behaviour", () => {
  it("gives each form instance its own control ids so labels stay bound", async () => {
    const schema = one([{ key: "host", label: "Host", type: "text" }]);
    const Two = defineComponent({
      render: () => [h(SchemaForm, { schema }), h(SchemaForm, { schema })],
    });
    const w = mount(Two);
    const [a, b] = w.findAll("input").map((i) => i.attributes("id"));
    expect(a).toBeTruthy();
    expect(a).not.toBe(b);
    expect(w.findAll("label").map((l) => l.attributes("for"))).toEqual([a, b]);
  });

  it("marks required fields and links help text for assistive tech", () => {
    const w = mount(SchemaForm, {
      props: {
        schema: one([
          {
            key: "host",
            label: "Host",
            type: "text",
            required: true,
            help: "DNS name",
          },
        ]),
      },
    });
    const input = w.find("input");
    expect(input.attributes("aria-required")).toBe("true");
    const help = w.find(`#${input.attributes("aria-describedby")}`);
    expect(help.text()).toBe("DNS name");
  });

  it("places nested errors on the nested control and focuses the first one", async () => {
    const w = mount(SchemaForm, {
      attachTo: document.body,
      props: {
        schema: one([
          { key: "name", label: "Name", type: "text" },
          {
            key: "rules",
            label: "Rules",
            type: "array",
            item: {
              key: "rule",
              label: "Rule",
              type: "object",
              fields: [
                { key: "port", label: "Port", type: "text", required: true },
              ],
            },
          },
        ]),
        modelValue: { name: "x", rules: [{ port: "1" }, { port: "" }] },
      },
    });
    (w.vm as unknown as FormVm).submit();
    await flushPromises();
    const invalid = w.findAll('[data-invalid="true"]');
    expect(invalid).toHaveLength(1);
    expect(invalid[0].attributes("data-field-path")).toBe("rules[1].port");
    expect(invalid[0].text()).toContain("Port is required.");
    expect(document.activeElement).toBe(invalid[0].find("input").element);
    expect(w.emitted("submit")).toBeUndefined();
    w.unmount();
  });

  it("shows server field errors on the matching controls", async () => {
    const w = mount(SchemaForm, {
      props: { schema: one([{ key: "host", label: "Host", type: "text" }]) },
    });
    (w.vm as unknown as FormVm).showErrors([
      { field: "host", path: "host", message: "Unreachable host." },
    ]);
    await flushPromises();
    expect(w.find('[data-field-path="host"]').text()).toContain(
      "Unreachable host.",
    );
    expect(w.find("input").attributes("aria-invalid")).toBe("true");
  });

  it("submits on Enter in a text input and on Ctrl+Enter in a textarea", async () => {
    const w = mount(SchemaForm, {
      props: {
        schema: one([
          { key: "host", label: "Host", type: "text" },
          { key: "notes", label: "Notes", type: "textarea" },
        ]),
      },
    });
    await w.find("input").trigger("keydown", { key: "Enter" });
    await w.find("textarea").trigger("keydown", { key: "Enter" });
    expect(w.emitted("submit")).toHaveLength(1);
    await w
      .find("textarea")
      .trigger("keydown", { key: "Enter", ctrlKey: true });
    expect(w.emitted("submit")).toHaveLength(2);
  });

  it("reports dirty only after the user changes a value", async () => {
    const w = mount(SchemaForm, {
      props: {
        schema: one([{ key: "host", label: "Host", type: "text" }]),
        modelValue: { host: "a" },
      },
    });
    const vm = w.vm as unknown as FormVm;
    expect(vm.isDirty()).toBe(false);
    await w.find("input").setValue("b");
    expect(vm.isDirty()).toBe(true);
  });

  it("passes the action's record to nested object fields, not the object's own value", async () => {
    const seen: string[] = [];
    installFetch((url) => {
      seen.push(url);
      return { body: { items: [] } };
    });
    mount(SchemaForm, {
      props: {
        connectionId: "c1",
        record: { db: "sales" },
        schema: one([
          {
            key: "target",
            label: "Target",
            type: "object",
            fields: [
              {
                key: "table",
                label: "Table",
                type: "select",
                optionsSource: {
                  routeId: "x.tables",
                  params: { db: "${record.db}" },
                },
              },
            ],
          },
        ]),
      },
    });
    await flushPromises();
    expect(seen.some((u) => u.includes("p.db=sales"))).toBe(true);
  });

  it("keeps nested row state with its row when a middle row is removed", async () => {
    const w = mount(SchemaForm, {
      props: {
        schema: one([
          {
            key: "rows",
            label: "Rows",
            type: "array",
            item: {
              key: "r",
              label: "Row",
              type: "object",
              fields: [
                {
                  key: "labels",
                  label: "Labels",
                  type: "map",
                  item: { key: "v", label: "Value", type: "text" },
                },
              ],
            },
          },
        ]),
        modelValue: {
          rows: [
            { labels: { a: "1" } },
            { labels: { b: "2" } },
            { labels: { c: "3" } },
          ],
        },
      },
    });
    const keyInputs = () =>
      w
        .findAll('input[aria-label^="Key"]')
        .map((i) => (i.element as HTMLInputElement).value);
    expect(keyInputs()).toEqual(["a", "b", "c"]);
    await w.find('button[aria-label="Remove Item 2"]').trigger("click");
    await flushPromises();
    expect(keyInputs()).toEqual(["a", "c"]);
  });

  it("reports duplicate and blank map keys instead of dropping entries", async () => {
    const w = mount(SchemaForm, {
      props: {
        schema: one([
          {
            key: "labels",
            label: "Labels",
            type: "map",
            item: { key: "v", label: "Value", type: "text" },
          },
        ]),
        modelValue: { labels: { app: "web" } },
      },
    });
    await w.find('button[aria-label="Add entry"]').trigger("click");
    const keys = w.findAll('input[aria-label^="Key"]');
    await keys[1].setValue("app");
    expect(w.text()).toContain('Duplicate key "app".');
    (w.vm as unknown as FormVm).submit();
    await flushPromises();
    expect(w.emitted("submit")).toBeUndefined();
    expect(
      w.find('[data-field-path="labels"]').attributes("data-invalid"),
    ).toBe("true");
  });
});

describe("rowOption", () => {
  it("uses the manifest-declared value and label keys", () => {
    const field: Field = {
      key: "c",
      label: "C",
      type: "select",
      optionValue: "id",
      optionLabel: "title",
    };
    expect(rowOption(field, { id: 7, title: "Seven", name: "x" })).toEqual({
      value: 7,
      label: "Seven",
    });
  });

  it("defaults to value/name and label/name", () => {
    const field: Field = { key: "c", label: "C", type: "select" };
    expect(rowOption(field, { name: "users" })).toEqual({
      value: "users",
      label: "users",
    });
    expect(rowOption(field, { column_name: "id" })).toEqual({
      value: "",
      label: "",
    });
  });
});
