import { userStorageKey } from "../lib/userStorage";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { setActivePinia, createPinia } from "pinia";
import { installFetch } from "../test/fetchMock";
import { BOOT_RETRY_DELAYS_MS, useAuthStore } from "./auth";
import { registerSessionCleanup } from "./session";
import { scopeStorageKey, useScopeStore } from "./scope";

const session = {
  user: { id: "u1", username: "alice", roles: ["operator"] },
  csrfToken: "csrf-xyz",
};

beforeEach(() => {
  setActivePinia(createPinia());
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("auth store", () => {
  it("bootstraps an established session from /auth/me", async () => {
    installFetch((url) => {
      if (url.endsWith("/api/auth/me")) return { body: session };
      return { status: 404, body: {} };
    });
    const auth = useAuthStore();
    await auth.ensureReady();
    expect(auth.isAuthenticated).toBe(true);
    expect(auth.user?.username).toBe("alice");
    expect(auth.ready).toBe(true);
  });

  it("clears on an unauthenticated bootstrap", async () => {
    installFetch(() => ({ status: 401, body: { error: "unauthorized" } }));
    const auth = useAuthStore();
    await auth.ensureReady();
    expect(auth.isAuthenticated).toBe(false);
    expect(auth.ready).toBe(true);
  });

  it("logs in and out", async () => {
    installFetch((url) => {
      if (url.endsWith("/api/auth/login"))
        return { body: { mfaRequired: false, session } };
      if (url.endsWith("/api/auth/logout")) return { body: { ok: true } };
      return { status: 404, body: {} };
    });
    const auth = useAuthStore();
    const result = await auth.login("alice", "pw");
    expect(result.mfaRequired).toBe(false);
    expect(auth.isAuthenticated).toBe(true);
    expect(auth.isAdmin).toBe(false);
    await auth.logout();
    expect(auth.isAuthenticated).toBe(false);
  });

  it("wipes session-scoped state on logout", async () => {
    installFetch((url) => {
      if (url.endsWith("/api/auth/login"))
        return { body: { mfaRequired: false, session } };
      if (url.endsWith("/api/auth/logout")) return { body: { ok: true } };
      return { status: 404, body: {} };
    });
    const wiped = vi.fn();
    registerSessionCleanup("test:auth-logout", wiped);
    const auth = useAuthStore();
    await auth.login("alice", "pw");
    await auth.logout();
    expect(wiped).toHaveBeenCalledTimes(1);
  });

  it("forgets saved scope filters on logout even when no scope store ran", async () => {
    installFetch((url) => {
      if (url.endsWith("/api/auth/logout")) return { body: { ok: true } };
      return { status: 404, body: {} };
    });
    localStorage.setItem(scopeStorageKey("u1", "c1"), '{"namespace":"prod"}');
    localStorage.setItem("shellcn:other", "kept");
    await useAuthStore().logout();
    expect(localStorage.getItem(scopeStorageKey("u1", "c1"))).toBeNull();
    expect(localStorage.getItem("shellcn:other")).toBe("kept");
    localStorage.removeItem("shellcn:other");
  });

  it("forgets saved scope filters and preferences when a reload finds the session expired", async () => {
    localStorage.setItem(scopeStorageKey("u1", "c1"), '{"namespace":"prod"}');
    localStorage.setItem(userStorageKey("u1", "recent-connections"), '["c1"]');
    installFetch(() => ({ status: 401, body: { error: "unauthorized" } }));
    await useAuthStore().ensureReady();
    expect(localStorage.getItem(scopeStorageKey("u1", "c1"))).toBeNull();
    expect(
      localStorage.getItem(userStorageKey("u1", "recent-connections")),
    ).toBeNull();
  });

  it.each([
    [
      "a 502 during a restart",
      () => ({ status: 502, body: { error: "bad gateway" } }),
    ],
    [
      "a network failure",
      () => {
        throw new TypeError("Failed to fetch");
      },
    ],
  ])(
    "keeps saved scope filters when bootstrap fails with %s",
    async (_, reply) => {
      localStorage.setItem(scopeStorageKey("u1", "c1"), '{"namespace":"prod"}');
      vi.useFakeTimers();
      installFetch(reply);
      const auth = useAuthStore();
      const ready = auth.ensureReady();
      await vi.runAllTimersAsync();
      await ready;
      vi.useRealTimers();
      expect(auth.isAuthenticated).toBe(false);
      expect(auth.unreachable).toBe(true);
      expect(localStorage.getItem(scopeStorageKey("u1", "c1"))).toBe(
        '{"namespace":"prod"}',
      );
      localStorage.clear();
    },
  );

  it("retries a session check the network dropped and stays signed in", async () => {
    vi.useFakeTimers();
    let calls = 0;
    installFetch(() => {
      calls += 1;
      if (calls === 1) throw new TypeError("Failed to fetch");
      return { body: session };
    });
    const auth = useAuthStore();
    const ready = auth.ensureReady();
    await vi.runAllTimersAsync();
    await ready;
    vi.useRealTimers();
    expect(calls).toBe(2);
    expect(auth.isAuthenticated).toBe(true);
    expect(auth.unreachable).toBe(false);
  });

  it("gives up after the retries without treating the user as signed out", async () => {
    vi.useFakeTimers();
    const fetch = installFetch(() => {
      throw new TypeError("Failed to fetch");
    });
    const auth = useAuthStore();
    const ready = auth.ensureReady();
    await vi.runAllTimersAsync();
    await ready;
    vi.useRealTimers();
    expect(fetch).toHaveBeenCalledTimes(BOOT_RETRY_DELAYS_MS.length + 1);
    expect(auth.unreachable).toBe(true);
  });

  it("does not retry a session the server rejected", async () => {
    const fetch = installFetch(() => ({
      status: 401,
      body: { error: "unauthorized" },
    }));
    const auth = useAuthStore();
    await auth.ensureReady();
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(auth.unreachable).toBe(false);
  });

  it("saves scope filters under the signed-in user", async () => {
    installFetch((url) => {
      if (url.endsWith("/api/auth/me")) return { body: session };
      return { status: 404, body: {} };
    });
    await useAuthStore().ensureReady();
    const scope = useScopeStore();
    scope.configure("c1", [{ param: "namespace" }]);
    scope.set("c1", "namespace", "prod");
    expect(localStorage.getItem(scopeStorageKey("u1", "c1"))).toBe(
      '{"namespace":"prod"}',
    );
    localStorage.clear();
  });

  it("completes a two-step login when 2FA is required", async () => {
    installFetch((url) => {
      if (url.endsWith("/api/auth/login"))
        return { body: { mfaRequired: true, mfaToken: "challenge-token" } };
      if (url.endsWith("/api/auth/login/mfa"))
        return { body: { mfaRequired: false, session } };
      return { status: 404, body: {} };
    });
    const auth = useAuthStore();
    const result = await auth.login("alice", "pw");
    expect(result.mfaRequired).toBe(true);
    expect(auth.awaitingMfa).toBe(true);
    expect(auth.isAuthenticated).toBe(false);

    await auth.completeMfa("123456");
    expect(auth.isAuthenticated).toBe(true);
    expect(auth.awaitingMfa).toBe(false);
  });

  it("bootstraps only once across concurrent callers", async () => {
    const fetchFn = installFetch((url) => {
      if (url.endsWith("/api/auth/me")) return { body: session };
      return { status: 404, body: {} };
    });
    const auth = useAuthStore();
    await Promise.all([auth.ensureReady(), auth.ensureReady()]);
    const meCalls = fetchFn.mock.calls.filter(([u]) =>
      String(u).endsWith("/api/auth/me"),
    );
    expect(meCalls).toHaveLength(1);
  });
});
