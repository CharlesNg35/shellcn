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

  it("says a confirmation does not match before the user submits", async () => {
    const w = mountProfile();
    await w.get("#cur-pw").setValue("old-password");
    await w.get("#new-pw").setValue("long-enough-1");
    await w.get("#confirm-pw").setValue("long-enough-2");
    await flushPromises();
    expect(w.get("#confirm-pw-error").text()).toBe(
      "The passwords do not match.",
    );
    expect(w.get("#confirm-pw").attributes("aria-describedby")).toBe(
      "confirm-pw-error",
    );
    expect(button(w, "Update password").attributes("disabled")).toBeDefined();

    await w.get("#confirm-pw").setValue("long-enough-1");
    expect(w.find("#confirm-pw-error").exists()).toBe(false);
    expect(button(w, "Update password").attributes("disabled")).toBeUndefined();
  });
});
