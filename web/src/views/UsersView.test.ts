import { describe, it, expect, vi, beforeEach } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { setActivePinia, createPinia } from "pinia";
import { useAuthStore } from "../stores/auth";
import { Role } from "../constants/roles";
import type { AdminUser } from "../types/projection";

const list = vi.fn<() => Promise<AdminUser[]>>();
const unlockLogin = vi.fn<(id: string) => Promise<AdminUser>>();
vi.mock("../api/admin", () => ({
  adminUsersApi: {
    list: () => list(),
    unlockLogin: (id: string) => unlockLogin(id),
  },
}));
vi.mock("../api/invitations", () => ({
  invitationsApi: { list: vi.fn(async () => []) },
}));
vi.mock("vue-router", () => ({ useRouter: () => ({ push: vi.fn() }) }));
const success = vi.fn();
const error = vi.fn();
vi.mock("../composables/useNotify", () => ({
  useNotify: () => ({ success, error }),
}));
const confirmAction = vi.fn();
vi.mock("../composables/useConfirmAction", () => ({
  useConfirmAction: () => ({ confirmDanger: vi.fn(), confirmAction }),
}));

import UsersView from "./UsersView.vue";

const base: AdminUser = {
  id: "u1",
  username: "alice",
  roles: [Role.Operator],
  disabled: false,
  protected: false,
};

beforeEach(() => {
  vi.clearAllMocks();
  setActivePinia(createPinia());
  useAuthStore().user = { id: "admin", username: "admin", roles: [Role.Admin] };
});

function unlockButton(w: ReturnType<typeof mount>) {
  return w.find('button[aria-label="Unlock sign-in for alice"]');
}

describe("UsersView sign-in unlock", () => {
  it("offers no unlock for an account that is not locked", async () => {
    list.mockResolvedValue([base]);
    const w = mount(UsersView);
    await flushPromises();
    expect(w.text()).toContain("alice");
    expect(w.text()).not.toContain("Sign-in locked");
    expect(unlockButton(w).exists()).toBe(false);
  });

  it("confirms, unlocks, toasts and reloads a locked account", async () => {
    list.mockResolvedValueOnce([{ ...base, loginLocked: true }]);
    list.mockResolvedValueOnce([base]);
    unlockLogin.mockResolvedValue(base);
    const w = mount(UsersView);
    await flushPromises();
    expect(w.text()).toContain("Sign-in locked");

    await unlockButton(w).trigger("click");
    expect(unlockLogin).not.toHaveBeenCalled();
    expect(confirmAction).toHaveBeenCalledOnce();
    await confirmAction.mock.calls[0][0].accept();
    await flushPromises();

    expect(unlockLogin).toHaveBeenCalledWith("u1");
    expect(success).toHaveBeenCalledWith("Sign-in unlocked", "alice");
    expect(w.text()).not.toContain("Sign-in locked");
  });

  it("reports a failed unlock", async () => {
    list.mockResolvedValue([{ ...base, loginLocked: true }]);
    unlockLogin.mockRejectedValue(new Error("forbidden"));
    const w = mount(UsersView);
    await flushPromises();
    await unlockButton(w).trigger("click");
    await confirmAction.mock.calls[0][0].accept();
    await flushPromises();
    expect(error).toHaveBeenCalledWith("Could not unlock sign-in", "forbidden");
  });
});
