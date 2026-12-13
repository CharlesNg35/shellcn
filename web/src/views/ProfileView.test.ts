import { describe, it, expect, beforeEach } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { useAuthStore } from "../stores/auth";
import ProfileView from "./ProfileView.vue";

function mountProfile() {
  const auth = useAuthStore();
  auth.user = {
    id: "u1",
    username: "ada",
    displayName: "Ada",
    email: "ada@example.com",
  } as typeof auth.user;
  return mount(ProfileView, {
    global: {
      stubs: {
        TwoFactorSection: true,
        AppPage: { template: "<div><slot /></div>" },
      },
    },
  });
}

function button(w: ReturnType<typeof mountProfile>, label: string) {
  const found = w.findAll("button").find((b) => b.text() === label);
  if (!found) throw new Error(`no ${label} button`);
  return found;
}

beforeEach(() => setActivePinia(createPinia()));

describe("ProfileView", () => {
  it("enables Save profile only once something changed", async () => {
    const w = mountProfile();
    expect(button(w, "Save profile").attributes("disabled")).toBeDefined();
    await w.get("#profile-name").setValue("Ada Lovelace");
    expect(button(w, "Save profile").attributes("disabled")).toBeUndefined();
    await w.get("#profile-name").setValue("Ada");
    expect(button(w, "Save profile").attributes("disabled")).toBeDefined();
  });

  function field(w: ReturnType<typeof mountProfile>, label: string) {
    const target = w.findAll("label").find((l) => l.text() === label);
    if (!target) throw new Error(`no ${label} label`);
    return w.get(`#${target.attributes("for")}`);
  }

  it("flags a mismatched confirmation once the field is left", async () => {
    const w = mountProfile();
    await field(w, "Current password").setValue("old-password");
    await field(w, "New password").setValue("long-enough-1");
    const confirm = field(w, "Confirm new password");
    await confirm.setValue("long-enough-2");
    await flushPromises();
    expect(w.text()).not.toContain("The passwords do not match.");
    expect(confirm.attributes("aria-invalid")).not.toBe("true");
    expect(button(w, "Update password").attributes("disabled")).toBeDefined();

    await confirm.trigger("blur");
    const errorId = confirm.attributes("aria-describedby");
    expect(errorId).toBeTruthy();
    const error = w.get(`#${errorId}`);
    expect(error.text()).toBe("The passwords do not match.");
    expect(error.attributes("aria-live")).toBe("polite");

    await confirm.setValue("long-enough-1");
    expect(w.text()).not.toContain("The passwords do not match.");
    expect(button(w, "Update password").attributes("disabled")).toBeUndefined();
  });

  it("says a short password is too short in words, not only in red", async () => {
    const w = mountProfile();
    const next = field(w, "New password");
    const hint = w.get(`#${next.attributes("aria-describedby")}`);
    expect(hint.attributes("aria-live")).toBe("polite");
    await next.setValue("short");
    expect(hint.text()).toBe("At least 8 characters.");
    expect(hint.classes()).not.toContain("text-red-500");
    await next.trigger("blur");
    expect(hint.text()).toBe("Too short: 5 of 8 characters.");
    expect(hint.classes()).toContain("text-red-500");
  });

  it("counts characters the way the server does", async () => {
    const w = mountProfile();
    const next = field(w, "New password");
    await next.setValue("🔑🔑🔑🔑🔑🔑🔑");
    await next.trigger("blur");
    const hint = w.get(`#${next.attributes("aria-describedby")}`);
    expect(hint.text()).toBe("Too short: 7 of 8 characters.");
    await next.setValue("🔑🔑🔑🔑🔑🔑🔑🔑");
    expect(hint.text()).toBe("At least 8 characters.");
    await next.setValue("        ");
    expect(hint.text()).toBe("A password cannot be only spaces.");
  });

  it("gives every password field its own generated id", () => {
    const w = mountProfile();
    const ids = [
      "Current password",
      "New password",
      "Confirm new password",
    ].map((label) => field(w, label).attributes("id"));
    expect(new Set(ids).size).toBe(3);
    for (const id of ids) expect(id).not.toMatch(/pw/);
  });
});
