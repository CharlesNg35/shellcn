import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { installFetch } from "@/test/fetchMock";
import SchemaForm from "./SchemaForm.vue";
import type { Schema } from "@/types/projection";

const schema: Schema = {
  groups: [
    {
      name: "Basic",
      fields: [{ key: "host", label: "Host", type: "text", required: true }],
    },
    {
      name: "Auth",
      fields: [
        {
          key: "auth",
          label: "Auth",
          type: "select",
          default: "password",
          options: [
            { label: "Password", value: "password" },
            { label: "Credential", value: "credential" },
          ],
        },
        {
          key: "password",
          label: "Password",
          type: "password",
          secret: true,
          visibleWhen: {
            allOf: [{ field: "auth", op: "eq", value: "password" }],
          },
        },
        {
          key: "credential_id",
          label: "Credential",
          type: "credential_ref",
          credential: { kind: "ssh_password", protocols: ["ssh"] },
          visibleWhen: {
            allOf: [{ field: "auth", op: "eq", value: "credential" }],
          },
        },
      ],
    },
  ],
};

beforeEach(() => {
  installFetch((url) =>
    url.includes("/credentials") ? { body: [] } : { body: {} },
  );
});
afterEach(() => vi.unstubAllGlobals());

describe("SchemaForm", () => {
  it("shows a group heading only when the form has several groups", () => {
    const one = mount(SchemaForm, {
      props: {
        schema: {
          groups: [
            {
              name: "Restore",
              fields: [{ key: "a", label: "A", type: "text" }],
            },
          ],
        },
      },
    });
    expect(one.get("legend").classes()).toContain("sr-only");
    expect(one.get("legend").text()).toBe("Restore");
    one.unmount();
    const two = mount(SchemaForm, {
      props: {
        schema: {
          groups: [
            { name: "One", fields: [{ key: "a", label: "A", type: "text" }] },
            { name: "Two", fields: [{ key: "b", label: "B", type: "text" }] },
          ],
        },
      },
    });
    for (const legend of two.findAll("legend"))
      expect(legend.classes()).not.toContain("sr-only");
    two.unmount();
  });

  it("keeps the heading of a form whose second group is hidden by a condition", async () => {
    const w = mount(SchemaForm, {
      props: {
        schema: {
          groups: [
            {
              name: "Basic",
              fields: [{ key: "more", label: "More", type: "toggle" }],
            },
            {
              name: "Advanced",
              fields: [
                {
                  key: "b",
                  label: "B",
                  type: "text",
                  visibleWhen: {
                    allOf: [{ field: "more", op: "eq", value: true }],
                  },
                },
              ],
            },
          ],
        },
        modelValue: { more: false },
      },
    });
    expect(w.findAll("legend")).toHaveLength(1);
    expect(w.get("legend").classes()).not.toContain("sr-only");
    w.unmount();
  });

  it("shows/hides fields by structured condition", async () => {
    const pw = mount(SchemaForm, {
      props: { schema, modelValue: { auth: "password" } },
    });
    await flushPromises();
    expect(pw.find('input[type="password"]').exists()).toBe(true);

    const cred = mount(SchemaForm, {
      props: { schema, modelValue: { auth: "credential" } },
    });
    await flushPromises();
    expect(cred.find('input[type="password"]').exists()).toBe(false);
    expect(cred.text()).toContain("Credential");
  });

  it("blocks submit and surfaces a validation error when required is empty", async () => {
    const w = mount(SchemaForm, { props: { schema, submitLabel: "Save" } });
    await w.find("form").trigger("submit");
    expect(w.emitted("submit")).toBeUndefined();
    expect(w.text()).toContain("required");
  });

  it("folds a collapsed group under its legend and opens it on an invalid field", async () => {
    const advanced: Schema = {
      groups: [
        {
          name: "Server",
          fields: [{ key: "host", label: "Host", type: "text" }],
        },
        {
          name: "Advanced",
          collapsed: true,
          fields: [
            { key: "timeout", label: "Timeout", type: "text", required: true },
          ],
        },
      ],
    };
    const w = mount(SchemaForm, {
      props: { schema: advanced, submitLabel: "Save" },
      attachTo: document.body,
    });
    await vi.dynamicImportSettled();
    await flushPromises();
    const toggle = w.get('button[aria-label="Advanced"]');
    expect(toggle.attributes("aria-expanded")).toBe("false");
    const region = w.get(`#${toggle.attributes("aria-controls")}`);
    expect(region.isVisible()).toBe(false);
    expect(w.findAll("button[aria-expanded]")).toHaveLength(1);

    await w.find("form").trigger("submit");
    await flushPromises();
    expect(w.emitted("submit")).toBeUndefined();
    expect(toggle.attributes("aria-expanded")).toBe("true");
    expect(region.isVisible()).toBe(true);

    await toggle.trigger("click");
    expect(toggle.attributes("aria-expanded")).toBe("false");
    w.unmount();
  });

  it("keeps the open state of two folded groups with the same name apart", async () => {
    const twin: Schema = {
      groups: [
        {
          name: "Advanced",
          collapsed: true,
          fields: [{ key: "a", label: "A", type: "text" }],
        },
        {
          name: "Advanced",
          collapsed: true,
          fields: [{ key: "b", label: "B", type: "text" }],
        },
      ],
    };
    const w = mount(SchemaForm, { props: { schema: twin } });
    await vi.dynamicImportSettled();
    await flushPromises();
    const toggles = w.findAll('button[aria-label="Advanced"]');
    expect(toggles).toHaveLength(2);
    await toggles[0].trigger("click");
    expect(toggles[0].attributes("aria-expanded")).toBe("true");
    expect(toggles[1].attributes("aria-expanded")).toBe("false");
  });

  it("opens a folded group whose saved values differ from its defaults", async () => {
    const folded = (name: string): Schema["groups"][number] => ({
      name,
      collapsed: true,
      fields: [
        { key: `${name}_port`, label: "Port", type: "number", default: 22 },
        { key: `${name}_note`, label: "Note", type: "text" },
      ],
    });
    const twoGroups: Schema = { groups: [folded("Tuned"), folded("Plain")] };
    const w = mount(SchemaForm, {
      props: {
        schema: twoGroups,
        modelValue: {
          Tuned_port: 2222,
          Tuned_note: "",
          Plain_port: 22,
          Plain_note: "",
        },
      },
      attachTo: document.body,
    });
    await vi.dynamicImportSettled();
    await flushPromises();
    const expanded = (name: string) =>
      w.get(`button[aria-label="${name}"]`).attributes("aria-expanded");
    expect(expanded("Tuned")).toBe("true");
    expect(expanded("Plain")).toBe("false");
    w.unmount();
  });

  it("emits validated values on submit", async () => {
    const w = mount(SchemaForm, { props: { schema, submitLabel: "Save" } });
    await flushPromises();
    await w.findAll("input")[0].setValue("10.0.0.1");
    await w.find("form").trigger("submit");
    const submitted = w.emitted("submit");
    expect(submitted).toBeTruthy();
    expect((submitted?.[0][0] as Record<string, unknown>).host).toBe(
      "10.0.0.1",
    );
  });

  it("renders multiselect and duration fields without falling back to plain text", async () => {
    const w = mount(SchemaForm, {
      props: {
        schema: {
          groups: [
            {
              name: "Advanced",
              fields: [
                {
                  key: "roles",
                  label: "Roles",
                  type: "multiselect",
                  options: [
                    { label: "Read", value: "read" },
                    { label: "Write", value: "write" },
                  ],
                },
                { key: "ttl", label: "TTL", type: "duration" },
              ],
            },
          ],
        },
        submitLabel: "Save",
      },
    });
    await flushPromises();
    expect(w.findComponent({ name: "MultiSelect" }).exists()).toBe(true);
    expect(w.find('input[placeholder="30s, 5m, 1h"]').exists()).toBe(true);
  });

  it("populates a field's choices from a route (optionsSource)", async () => {
    const seen: string[] = [];
    installFetch((url) => {
      seen.push(url);
      return url.includes("table.columns")
        ? {
            body: {
              items: [{ name: "id" }, { name: "email" }],
              nextCursor: "",
              total: 2,
            },
          }
        : { body: {} };
    });
    const w = mount(SchemaForm, {
      props: {
        connectionId: "c1",
        resource: {
          kind: "table",
          namespace: "public",
          name: "users",
          uid: "u1",
        },
        record: { schema: "audit" },
        schema: {
          groups: [
            {
              name: "Index",
              fields: [
                {
                  key: "columns",
                  label: "Columns",
                  type: "multiselect",
                  optionsSource: {
                    routeId: "postgresql.table.columns",
                    params: {
                      schema: "${record.schema}",
                      table: "${resource.name}",
                    },
                  },
                },
              ],
            },
          ],
        },
      },
    });
    await flushPromises();
    expect(w.findComponent({ name: "MultiSelect" }).props("options")).toEqual([
      { value: "id", label: "id" },
      { value: "email", label: "email" },
    ]);
    expect(seen[0]).toContain("p.schema=audit");
    expect(seen[0]).toContain("p.table=users");
  });

  it("renders number fields without locale digit grouping", async () => {
    const w = mount(SchemaForm, {
      props: {
        schema: {
          groups: [
            {
              name: "Basic",
              fields: [{ key: "port", label: "Port", type: "number" }],
            },
          ],
        },
        modelValue: { port: 6379 },
      },
    });
    await flushPromises();
    expect(w.findComponent({ name: "InputNumber" }).props("useGrouping")).toBe(
      false,
    );
  });

  it("renders a plain number input (no stepper buttons) with bounds", async () => {
    const w = mount(SchemaForm, {
      props: {
        schema: {
          groups: [
            {
              name: "Limits",
              fields: [
                {
                  key: "timeout",
                  label: "Timeout",
                  type: "number",
                  validators: [{ type: "min", value: 1 }],
                },
              ],
            },
          ],
        },
        modelValue: { timeout: 30 },
      },
    });
    await flushPromises();
    const num = w.findComponent({ name: "InputNumber" });
    expect(num.props("showButtons")).toBeFalsy();
    expect(num.props("min")).toBe(1);
  });

  it("commits a number while it is typed, before the field blurs", async () => {
    const w = mount(SchemaForm, {
      props: {
        schema: {
          groups: [
            {
              name: "Restore",
              fields: [{ key: "vmid", label: "VMID", type: "number" }],
            },
          ],
        },
        modelValue: {},
      },
    });
    await flushPromises();
    const input = w.find("input");
    for (const key of ["1", "0", "1"]) {
      await input.trigger("keypress", { key, code: `Digit${key}` });
    }
    const emitted = w.emitted("update:modelValue") ?? [];
    expect(emitted.at(-1)?.[0]).toMatchObject({ vmid: 101 });
  });

  it("commits a typed number once, not again on blur", async () => {
    const w = mount(SchemaForm, {
      props: {
        schema: {
          groups: [
            {
              name: "Restore",
              fields: [{ key: "vmid", label: "VMID", type: "number" }],
            },
          ],
        },
        modelValue: {},
      },
    });
    await flushPromises();
    const input = w.find("input");
    for (const key of ["1", "0", "5"]) {
      await input.trigger("keypress", { key, code: `Digit${key}` });
    }
    await input.trigger("blur");
    await flushPromises();
    const values = (w.emitted("update:modelValue") ?? [])
      .map((e) => (e[0] as { vmid?: unknown }).vmid)
      .filter((v) => v !== undefined);
    expect(values).toEqual([1, 10, 105]);
  });

  it("reports the label of the option each value matches", async () => {
    const w = mount(SchemaForm, {
      props: {
        schema: {
          groups: [
            {
              name: "Restore",
              fields: [
                {
                  key: "vmid",
                  label: "VMID",
                  type: "autocomplete",
                  options: [{ label: "VM 100 (web)", value: "100" }],
                },
              ],
            },
          ],
        },
        modelValue: { vmid: "100" },
      },
    });
    await flushPromises();
    expect(w.emitted("update:optionLabels")?.at(-1)?.[0]).toEqual({
      vmid: "VM 100 (web)",
    });
    await w.setProps({ modelValue: { vmid: "300" } });
    await flushPromises();
    expect(w.emitted("update:optionLabels")?.at(-1)?.[0]).toEqual({});
  });

  it("renders a stepper field as bounded +/- buttons", async () => {
    const w = mount(SchemaForm, {
      props: {
        schema: {
          groups: [
            {
              name: "Scale",
              fields: [
                {
                  key: "replicas",
                  label: "Replicas",
                  type: "stepper",
                  validators: [
                    { type: "min", value: 0 },
                    { type: "max", value: 10 },
                  ],
                },
              ],
            },
          ],
        },
        modelValue: { replicas: 3 },
      },
    });
    await flushPromises();
    const num = w.findComponent({ name: "InputNumber" });
    expect(num.props("showButtons")).toBe(true);
    expect(num.props("min")).toBe(0);
    expect(num.props("max")).toBe(10);
  });

  it("renders a slider field with bounds and a value readout", async () => {
    const w = mount(SchemaForm, {
      props: {
        schema: {
          groups: [
            {
              name: "Tuning",
              fields: [
                {
                  key: "weight",
                  label: "Weight",
                  type: "slider",
                  step: 5,
                  validators: [
                    { type: "min", value: 0 },
                    { type: "max", value: 50 },
                  ],
                },
              ],
            },
          ],
        },
        modelValue: { weight: 25 },
      },
    });
    await flushPromises();
    const slider = w.findComponent({ name: "Slider" });
    expect(slider.exists()).toBe(true);
    expect(slider.props("max")).toBe(50);
    expect(slider.props("step")).toBe(5);
    expect(w.text()).toContain("25");
  });

  it("renders radio options and email inputs by type", async () => {
    const w = mount(SchemaForm, {
      props: {
        schema: {
          groups: [
            {
              name: "Profile",
              fields: [
                { key: "contact", label: "Contact", type: "email" },
                {
                  key: "mode",
                  label: "Mode",
                  type: "radio",
                  default: "ro",
                  options: [
                    { label: "Read-only", value: "ro" },
                    { label: "Read-write", value: "rw" },
                  ],
                },
              ],
            },
          ],
        },
      },
    });
    await flushPromises();
    expect(w.find('input[type="email"]').exists()).toBe(true);
    expect(w.findAllComponents({ name: "RadioButton" })).toHaveLength(2);
  });

  it("applies manifest defaults to toggle fields", async () => {
    const w = mount(SchemaForm, {
      props: {
        schema: {
          groups: [
            {
              name: "Safety",
              fields: [
                {
                  key: "read_only",
                  label: "Read-only mode",
                  type: "toggle",
                  default: true,
                },
              ],
            },
          ],
        },
      },
    });
    await flushPromises();

    expect(w.findComponent({ name: "ToggleSwitch" }).props("modelValue")).toBe(
      true,
    );
    expect(w.find('input[role="switch"]').attributes("checked")).toBeDefined();
    const switchId = w.find('input[role="switch"]').attributes("id");
    expect(switchId).toMatch(/read_only$/);
    expect(w.find("label").attributes("for")).toBe(switchId);
    expect(w.find('[data-pc-section="slider"]').classes()).toContain(
      "data-[p~=checked]:bg-primary-500",
    );
    expect(w.emitted("update:modelValue")?.at(-1)?.[0]).toMatchObject({
      read_only: true,
    });
  });

  it("omits hidden conditional fields from submit payloads", async () => {
    const w = mount(SchemaForm, {
      props: {
        schema,
        submitLabel: "Save",
        modelValue: {
          host: "10.0.0.1",
          auth: "credential",
          credential_id: "cred-1",
          password: "stale-secret",
        },
      },
    });
    await flushPromises();
    await w.find("form").trigger("submit");
    const payload = w.emitted("submit")?.[0][0] as Record<string, unknown>;
    expect(payload.auth).toBe("credential");
    expect(payload.credential_id).toBe("cred-1");
    expect(payload).not.toHaveProperty("password");
  });

  it("parses a JSON field's text into an object on submit", async () => {
    const jsonSchema: Schema = {
      groups: [
        { name: "Doc", fields: [{ key: "body", label: "Body", type: "json" }] },
      ],
    };
    const w = mount(SchemaForm, {
      props: { schema: jsonSchema, modelValue: { body: '{"a":1}' } },
    });
    await flushPromises();
    (w.vm as unknown as { submit: () => void }).submit();
    await flushPromises();
    const payload = w.emitted("submit")?.[0][0] as Record<string, unknown>;
    expect(payload.body).toEqual({ a: 1 });
  });

  it("blocks submit and surfaces an error on invalid JSON", async () => {
    const jsonSchema: Schema = {
      groups: [
        { name: "Doc", fields: [{ key: "body", label: "Body", type: "json" }] },
      ],
    };
    const w = mount(SchemaForm, {
      props: { schema: jsonSchema, modelValue: { body: "{not json" } },
    });
    await flushPromises();
    (w.vm as unknown as { submit: () => void }).submit();
    await flushPromises();
    expect(w.emitted("submit")).toBeUndefined();
    expect(w.text()).toContain("valid JSON");
  });

  it("submits an object-valued JSON default unchanged", async () => {
    const jsonSchema: Schema = {
      groups: [
        {
          name: "Doc",
          fields: [
            { key: "body", label: "Body", type: "json", default: { x: true } },
          ],
        },
      ],
    };
    const w = mount(SchemaForm, { props: { schema: jsonSchema } });
    await flushPromises();
    (w.vm as unknown as { submit: () => void }).submit();
    await flushPromises();
    const payload = w.emitted("submit")?.[0][0] as Record<string, unknown>;
    expect(payload.body).toEqual({ x: true });
  });

  it("uses ambient context for visibility", async () => {
    const contextual: Schema = {
      groups: [
        {
          name: "Target",
          fields: [
            {
              key: "endpoint",
              label: "Endpoint",
              type: "text",
              required: true,
              visibleWhen: {
                allOf: [{ field: "$transport", op: "eq", value: "direct" }],
              },
            },
          ],
        },
      ],
    };
    const w = mount(SchemaForm, {
      props: {
        schema: contextual,
        submitLabel: "Save",
        modelValue: { endpoint: "127.0.0.1:2375" },
        context: { $transport: "agent" },
      },
    });
    await flushPromises();
    expect(w.text()).not.toContain("Endpoint");
    await w.find("form").trigger("submit");
    const payload = w.emitted("submit")?.[0][0] as Record<string, unknown>;
    expect(payload).not.toHaveProperty("endpoint");
  });

  it("interpolates resource defaults for action forms", async () => {
    const restoreSchema: Schema = {
      groups: [
        {
          name: "Restore",
          fields: [
            {
              key: "archive",
              label: "Backup archive",
              type: "text",
              default: "${resource.uid}",
              required: true,
            },
          ],
        },
      ],
    };
    const w = mount(SchemaForm, {
      props: {
        schema: restoreSchema,
        submitLabel: "Restore",
        resource: {
          kind: "backup",
          uid: "vzdump-qemu-101-2026_06_13-10_00_00.vma.zst",
          name: "VM 101 backup",
        },
      },
    });
    await flushPromises();
    await w.find("form").trigger("submit");
    const payload = w.emitted("submit")?.[0][0] as Record<string, unknown>;
    expect(payload.archive).toBe("vzdump-qemu-101-2026_06_13-10_00_00.vma.zst");
  });

  it("interpolates typed record defaults for row action forms", async () => {
    const editSchema: Schema = {
      groups: [
        {
          name: "DNS record",
          fields: [
            {
              key: "name",
              label: "Name",
              type: "text",
              default: "${record.name}",
            },
            {
              key: "ttl",
              label: "TTL",
              type: "number",
              default: "${record.ttl}",
            },
            {
              key: "proxied",
              label: "Proxied",
              type: "toggle",
              default: "${record.proxied}",
            },
          ],
        },
      ],
    };
    const w = mount(SchemaForm, {
      props: {
        schema: editSchema,
        submitLabel: "Save",
        record: { name: "www.example.com", ttl: 300, proxied: true },
      },
    });
    await flushPromises();
    await w.find("form").trigger("submit");
    const payload = w.emitted("submit")?.[0][0] as Record<string, unknown>;
    expect(payload).toMatchObject({
      name: "www.example.com",
      ttl: 300,
      proxied: true,
    });
  });

  it("interpolates record defaults inside nested object and array fields", async () => {
    const editSchema: Schema = {
      groups: [
        {
          name: "Rule",
          fields: [
            {
              key: "rule",
              label: "Rule",
              type: "object",
              fields: [
                {
                  key: "expression",
                  label: "Expression",
                  type: "text",
                  default: "${record.filter.expression}",
                },
              ],
            },
            {
              key: "hosts",
              label: "Hosts",
              type: "array",
              minItems: 1,
              item: {
                key: "host",
                label: "Host",
                type: "text",
                default: "${record.host}",
              },
            },
          ],
        },
      ],
    };
    const w = mount(SchemaForm, {
      props: {
        schema: editSchema,
        submitLabel: "Save",
        record: {
          filter: { expression: 'http.host eq "example.com"' },
          host: "example.com",
        },
      },
    });
    await flushPromises();
    await w.find("form").trigger("submit");
    const payload = w.emitted("submit")?.[0][0] as Record<string, unknown>;
    expect(payload).toEqual({
      rule: { expression: 'http.host eq "example.com"' },
      hosts: ["example.com"],
    });
  });

  it("keeps unresolved token defaults literal", async () => {
    const tokenSchema: Schema = {
      groups: [
        {
          name: "Action",
          fields: [
            {
              key: "name",
              label: "Name",
              type: "text",
              default: "${resource.name}",
            },
          ],
        },
      ],
    };
    const w = mount(SchemaForm, {
      props: { schema: tokenSchema, submitLabel: "Run" },
    });
    await flushPromises();
    await w.find("form").trigger("submit");
    const payload = w.emitted("submit")?.[0][0] as Record<string, unknown>;
    expect(payload.name).toBe("${resource.name}");
  });

  it("keeps secret fields write-only (set/replace, value never in a readable field)", async () => {
    const w = mount(SchemaForm, {
      props: { schema, secretsSet: { password: true } },
    });
    expect(w.text()).toContain("Set");
    expect(w.text()).toContain("Replace");
    // No password input is shown until the user chooses to replace.
    expect(w.find('input[type="password"]').exists()).toBe(false);
  });

  it("does not require an already-set secret left untouched on edit", async () => {
    const requiredSecret: Schema = {
      groups: [
        {
          name: "Auth",
          fields: [
            {
              key: "token",
              label: "Token",
              type: "password",
              secret: true,
              required: true,
            },
          ],
        },
      ],
    };
    const w = mount(SchemaForm, {
      props: { schema: requiredSecret, secretsSet: { token: true } },
    });
    (w.vm as unknown as { submit: () => void }).submit();
    await flushPromises();
    const submitted = w.emitted("submit");
    expect(submitted).toBeTruthy();
    // The kept secret is neither blocked nor resubmitted.
    expect(submitted?.[0][0]).not.toHaveProperty("token");
  });

  it("preserves an unreadable configured credential without submitting its id", async () => {
    const requiredCredential: Schema = {
      groups: [
        {
          name: "Auth",
          fields: [
            {
              key: "credential_id",
              label: "Credential",
              type: "credential_ref",
              required: true,
              credential: { kind: "ssh_password", protocols: ["ssh"] },
            },
          ],
        },
      ],
    };
    const w = mount(SchemaForm, {
      props: {
        schema: requiredCredential,
        credentialStates: {
          credential_id: { state: "set", readable: false },
        },
      },
    });

    (w.vm as unknown as { submit: () => void }).submit();
    await flushPromises();

    const submitted = w.emitted("submit");
    expect(submitted).toBeTruthy();
    expect(submitted?.[0][0]).not.toHaveProperty("credential_id");
    expect(submitted?.[0][1]).toEqual({
      preserveCredentials: ["credential_id"],
    });
  });

  it("requires a new credential after the user chooses to replace a hidden one", async () => {
    const requiredCredential: Schema = {
      groups: [
        {
          name: "Auth",
          fields: [
            {
              key: "credential_id",
              label: "Credential",
              type: "credential_ref",
              required: true,
              credential: { kind: "ssh_password", protocols: ["ssh"] },
            },
          ],
        },
      ],
    };
    const w = mount(SchemaForm, {
      props: {
        schema: requiredCredential,
        credentialStates: {
          credential_id: { state: "set", readable: false },
        },
      },
    });
    await flushPromises();

    await w.find("button").trigger("click");
    (w.vm as unknown as { submit: () => void }).submit();
    await flushPromises();

    expect(w.emitted("submit")).toBeUndefined();
    expect(w.text()).toContain("required");
  });
});
