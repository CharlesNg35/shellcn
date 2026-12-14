import { defineStore } from "pinia";
import { computed, ref } from "vue";
import { ApiError, setCsrfToken } from "../api/client";
import { authApi, type AuthUser, type SessionDTO } from "../api/auth";
import { Role } from "../constants/roles";
import "./graphPositions";
import { resetSession } from "./session";
import { clearStoredScope, setScopeOwner } from "./scope";
import { purgeUserStorage } from "../lib/userStorage";
import { createAuthChannel } from "./authChannel";

export type { AuthUser };

// A network blip (a Wi-Fi or VPN switch, a gateway restart) during the
// session check is retried before the app decides anything about the session.
export const BOOT_RETRY_DELAYS_MS = [250, 1000];

function transient(e: unknown): boolean {
  return e instanceof ApiError && (e.status === 0 || e.status >= 500);
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

export const useAuthStore = defineStore("auth", () => {
  const user = ref<AuthUser | null>(null);
  const ready = ref(false);
  // The session check never reached the server, so whether the user is
  // signed in is unknown: the app shows a retry instead of the login page.
  const unreachable = ref(false);
  // Set to true after sign-in when the user should be nudged to enable 2FA.
  const mfaReminder = ref(false);
  // Challenge token carried between the password and second-factor login steps.
  const pendingMfaToken = ref<string | null>(null);
  // Why the browser session ended while the app was open (a stream closed
  // with 4401), shown on the login page until the next sign-in.
  const signInNotice = ref<string | null>(null);
  let bootstrapPromise: Promise<void> | null = null;
  const siblings = createAuthChannel(() => user.value?.id ?? "");

  const isAuthenticated = computed(() => user.value !== null);
  const roles = computed<Role[]>(() => user.value?.roles ?? []);
  const isAdmin = computed(() => roles.value.includes(Role.Admin));
  const twoFactorEnabled = computed(
    () => user.value?.twoFactorEnabled ?? false,
  );
  const awaitingMfa = computed(() => pendingMfaToken.value !== null);
  // Viewers consume only shared resources; operators/admins may create their own.
  const canCreate = computed(
    () =>
      roles.value.includes(Role.Operator) || roles.value.includes(Role.Admin),
  );

  function apply(session: SessionDTO): void {
    user.value = session.user;
    setScopeOwner(session.user.id);
    setCsrfToken(session.csrfToken);
    mfaReminder.value = session.mfaReminder;
    pendingMfaToken.value = null;
    signInNotice.value = null;
    ready.value = true;
  }

  function endSignIn(notice: string): void {
    signInNotice.value = notice;
  }

  function clear(): void {
    user.value = null;
    setScopeOwner("");
    setCsrfToken("");
    mfaReminder.value = false;
    pendingMfaToken.value = null;
  }

  async function me(): Promise<SessionDTO> {
    for (const delay of BOOT_RETRY_DELAYS_MS) {
      try {
        return await authApi.me();
      } catch (e) {
        if (!transient(e)) throw e;
        await sleep(delay);
      }
    }
    return authApi.me();
  }

  async function bootstrap(): Promise<void> {
    try {
      apply(await me());
    } catch (e) {
      clear();
      unreachable.value = transient(e);
      // A reload with an expired session never reaches logout or the 401
      // handler, so saved filters and preferences are dropped here too. Any
      // other failure (a restart, a network blip) says nothing about the session.
      if (e instanceof ApiError && e.status === 401) {
        clearStoredScope();
        purgeUserStorage();
      }
    } finally {
      ready.value = true;
    }
  }

  // Bootstraps exactly once, awaited by the router guard.
  function ensureReady(): Promise<void> {
    if (!bootstrapPromise) bootstrapPromise = bootstrap();
    return bootstrapPromise;
  }

  // Returns mfaRequired; when true the caller collects a code and calls completeMfa.
  async function login(
    username: string,
    password: string,
  ): Promise<{ mfaRequired: boolean }> {
    const result = await authApi.login(username, password);
    if (result.mfaRequired && result.mfaToken) {
      pendingMfaToken.value = result.mfaToken;
      return { mfaRequired: true };
    }
    if (result.session) {
      apply(result.session);
      siblings.announce(result.session.user.id);
    }
    return { mfaRequired: false };
  }

  async function completeMfa(code: string): Promise<void> {
    if (!pendingMfaToken.value) throw new Error("no pending sign-in");
    const result = await authApi.loginMfa(pendingMfaToken.value, code);
    if (result.session) {
      apply(result.session);
      siblings.announce(result.session.user.id);
    }
  }

  function cancelMfa(): void {
    pendingMfaToken.value = null;
  }

  async function changePassword(
    currentPassword: string,
    newPassword: string,
  ): Promise<void> {
    apply(await authApi.changePassword(currentPassword, newPassword));
  }

  async function refresh(): Promise<void> {
    apply(await authApi.me());
  }

  function dismissReminder(): void {
    mfaReminder.value = false;
  }

  async function logout(): Promise<void> {
    try {
      await authApi.logout();
    } finally {
      clear();
      // Saved scopes outlive the store, so they're cleared even when no scope
      // store was created in this page load.
      clearStoredScope();
      resetSession();
      siblings.announce("");
    }
  }

  return {
    user,
    ready,
    signInNotice,
    endSignIn,
    unreachable,
    mfaReminder,
    isAuthenticated,
    isAdmin,
    canCreate,
    twoFactorEnabled,
    awaitingMfa,
    ensureReady,
    bootstrap,
    login,
    completeMfa,
    cancelMfa,
    changePassword,
    refresh,
    dismissReminder,
    logout,
    clear,
  };
});
