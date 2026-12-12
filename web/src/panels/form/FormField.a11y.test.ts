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
