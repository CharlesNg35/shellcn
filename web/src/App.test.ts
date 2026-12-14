import { userStorageKey } from "./lib/userStorage";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createRouter, createMemoryHistory, type Router } from "vue-router";
import { createPinia, setActivePinia } from "pinia";
import { installFetch } from "./test/fetchMock";
import { useAuthStore } from "./stores/auth";
import { ApiError, reportApiError } from "./api/client";
import { useDesktopViewport } from "./test/viewport";
import App from "./App.vue";
import { chunkError } from "./lib/chunkErrors";
import { scopeStorageKey, useScopeStore } from "./stores/scope";

const addToast = vi.hoisted(() => vi.fn());
const removeToast = vi.hoisted(() => vi.fn());

vi.mock("primevue/usetoast", () => ({
  useToast: () => ({ add: addToast, remove: removeToast }),
}));

const connections = [
  {
    id: "a",
    name: "alpha-host",
    protocol: "ssh",
    icon: { type: "lucide", value: "terminal" },
    transport: "direct",
    online: true,
  },
];
const plugins = [
  {
    name: "ssh",
    title: "SSH",
    icon: { type: "lucide", value: "terminal" },
    category: {
      key: "shell",
      label: "Shell & terminal",
      icon: { type: "lucide", value: "terminal" },
      order: 10,
    },
  },
];

function testRouter(): Router {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      {
        path: "/login",
        name: "login",
        component: () => import("./views/LoginView.vue"),
      },
      {
        path: "/",
        component: () => import("./components/AppShell.vue"),
        children: [
          {
            path: "",
            name: "home",
            component: () => import("./views/HomeView.vue"),
          },
          {
            path: "c/:id",
            name: "connection",
            component: () => import("./views/ConnectionWorkspace.vue"),
            props: true,
          },
          {
            path: "credentials",
            name: "credentials",
            component: () => import("./views/CredentialsView.vue"),
          },
          {
            path: "settings/profile",
            name: "profile",
            component: () => import("./views/ProfileView.vue"),
          },
          {
            path: "recordings",
            name: "recordings",
            component: () => import("./views/RecordingsView.vue"),
          },
          {
            path: "settings",
            name: "settings",
            component: () => import("./views/SettingsView.vue"),
          },
        ],
      },
    ],
  });
}

beforeEach(() => {
  useDesktopViewport();
  localStorage.clear();
  addToast.mockClear();
  installFetch((url) => {
    if (url.endsWith("/api/connections")) return { body: connections };
    if (url.endsWith("/api/connection-folders")) return { body: [] };
    if (url.endsWith("/api/plugins")) return { body: plugins };
    return { status: 404, body: { error: "not found" } };
  });
});

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("App shell", () => {
  it("shows a branded loader while the session bootstrap is pending", async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const auth = useAuthStore();
    auth.ready = false;

    const router = testRouter();
    router.push("/");
    await router.isReady();
    const wrapper = mount(App, {
      global: { plugins: [pinia, router] },
    });

    expect(wrapper.get('[role="status"]').attributes("aria-label")).toBe(
      "Loading ShellCN",
    );
    expect(wrapper.findComponent({ name: "AppLogo" }).exists()).toBe(false);
  });

  it("replaces the endless loader with an error and a retry when a chunk fails", async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    useAuthStore().ready = false;
    const router = testRouter();
    router.push("/");
    await router.isReady();
    const wrapper = mount(App, { global: { plugins: [pinia, router] } });

    chunkError.value = new TypeError(
      "Failed to fetch dynamically imported module: /assets/x.js",
    );
    await flushPromises();
    const alert = wrapper.get('[data-test="chunk-load-error"]');
    expect(alert.attributes("role")).toBe("alert");
    const reload = vi.fn();
    vi.stubGlobal("location", { ...window.location, reload });
    await alert.get("button").trigger("click");
    expect(reload).toHaveBeenCalled();
    chunkError.value = null;
    wrapper.unmount();
  });

  it("offers a retry instead of the login page when the session check cannot reach the server", async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const auth = useAuthStore();
    auth.ready = true;
    auth.unreachable = true;
    const router = testRouter();
    router.push("/");
    await router.isReady();
    const wrapper = mount(App, { global: { plugins: [pinia, router] } });
    await flushPromises();
    const alert = wrapper.get('[data-test="chunk-load-error"]');
    expect(alert.text()).toContain(
      "did not answer while checking your session",
    );
    expect(alert.get("button").text()).toBe("Retry");
    wrapper.unmount();
  });

  it("renders the shell and the loaded connections", async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    // App gates the shell behind a session-ready bootstrap; mark it authenticated.
    const auth = useAuthStore();
    auth.user = { id: "u", username: "op", roles: ["viewer"] };
    auth.ready = true;

    const router = testRouter();
    router.push("/");
    await router.isReady();
    const wrapper = mount(App, {
      global: { plugins: [pinia, router] },
    });
    await flushPromises();

    expect(wrapper.text()).toContain("ShellCN");
    expect(wrapper.text()).toContain("alpha-host");
  });

  it("collapses the sidebar utility menu so connections get more height", async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const auth = useAuthStore();
    auth.user = { id: "u", username: "op", roles: ["viewer"] };
    auth.ready = true;

    const router = testRouter();
    router.push("/");
    await router.isReady();
    const wrapper = mount(App, {
      global: { plugins: [pinia, router] },
    });
    await flushPromises();

    const menu = wrapper.get("#sidebar-utility-menu");
    const hide = wrapper.get('button[aria-label="Hide sidebar menu"]');
    expect(menu.isVisible()).toBe(true);
    expect(menu.attributes("aria-hidden")).toBe("false");
    expect(wrapper.get('button[aria-label="Sign out"]').isVisible()).toBe(true);
    expect(hide.attributes("aria-expanded")).toBe("true");

    await hide.trigger("click");

    expect(menu.attributes("aria-hidden")).toBe("true");
    expect(wrapper.get('button[aria-label="Sign out"]').isVisible()).toBe(true);
    expect(
      wrapper
        .get('button[aria-label="Show sidebar menu"]')
        .attributes("aria-expanded"),
    ).toBe("false");
    expect(localStorage.getItem("shellcn:sidebar-menu:open")).toBe("false");

    wrapper.unmount();
    const nextPinia = createPinia();
    setActivePinia(nextPinia);
    const nextAuth = useAuthStore();
    nextAuth.user = { id: "u", username: "op", roles: ["viewer"] };
    nextAuth.ready = true;
    const nextRouter = testRouter();
    nextRouter.push("/");
    await nextRouter.isReady();
    const restored = mount(App, {
      global: { plugins: [nextPinia, nextRouter] },
    });
    await flushPromises();

    expect(
      restored.get("#sidebar-utility-menu").attributes("aria-hidden"),
    ).toBe("true");
    expect(restored.get('button[aria-label="Sign out"]').isVisible()).toBe(
      true,
    );
  });

  it("dedupes repeated global network error toasts", async () => {
    const now = vi.spyOn(Date, "now");
    now.mockReturnValue(1_000);
    const pinia = createPinia();
    setActivePinia(pinia);
    const auth = useAuthStore();
    auth.user = { id: "u", username: "op", roles: ["viewer"] };
    auth.ready = true;

    const router = testRouter();
    router.push("/");
    await router.isReady();
    mount(App, {
      global: { plugins: [pinia, router] },
    });
    await flushPromises();

    const message = "Network error. Is the gateway reachable?";
    reportApiError(new ApiError(0, message));
    await flushPromises();
    expect(addToast).toHaveBeenCalledTimes(1);

    now.mockReturnValue(2_000);
    reportApiError(new ApiError(0, message));
    await flushPromises();
    expect(addToast).toHaveBeenCalledTimes(1);

    now.mockReturnValue(12_001);
    reportApiError(new ApiError(0, message));
    await flushPromises();
    expect(addToast).toHaveBeenCalledTimes(2);
  });

  it("shows each refusal of a burst once, keeps a different one, and clears them when the scope changes", async () => {
    vi.spyOn(Date, "now").mockReturnValue(1_000);
    addToast.mockClear();
    removeToast.mockClear();
    const pinia = createPinia();
    setActivePinia(pinia);
    const auth = useAuthStore();
    auth.user = { id: "u", username: "op", roles: ["viewer"] };
    auth.ready = true;
    const router = testRouter();
    router.push("/");
    await router.isReady();
    mount(App, { global: { plugins: [pinia, router] } });
    await flushPromises();

    for (const kind of ["pods", "namespaces", "pods", "namespaces"]) {
      reportApiError(new ApiError(403, `${kind} is forbidden`));
    }
    await flushPromises();
    expect(addToast).toHaveBeenCalledTimes(2);
    expect(addToast.mock.calls.map(([m]) => m.detail)).toEqual([
      "pods is forbidden",
      "namespaces is forbidden",
    ]);

    const scope = useScopeStore();
    scope.configure("a", [{ param: "context" }]);
    scope.set("a", "context", "prod");
    await flushPromises();
    expect(removeToast).toHaveBeenCalledWith(addToast.mock.calls[0]![0]);
    expect(removeToast).toHaveBeenCalledWith(addToast.mock.calls[1]![0]);

    reportApiError(new ApiError(403, "pods is forbidden"));
    await flushPromises();
    expect(addToast).toHaveBeenCalledTimes(3);
  });

  it("forgets saved scope filters when the session expires", async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const auth = useAuthStore();
    auth.user = { id: "u", username: "op", roles: ["viewer"] };
    auth.ready = true;
    localStorage.setItem(scopeStorageKey("u", "a"), '{"namespace":"prod"}');
    localStorage.setItem(
      userStorageKey("u", "files.bookmarks"),
      '{"a":["/srv"]}',
    );

    const router = testRouter();
    router.push("/");
    await router.isReady();
    mount(App, { global: { plugins: [pinia, router] } });
    await flushPromises();

    reportApiError(new ApiError(401, "session expired", true));
    await flushPromises();
    expect(localStorage.getItem(scopeStorageKey("u", "a"))).toBeNull();
    expect(
      localStorage.getItem(userStorageKey("u", "files.bookmarks")),
    ).toBeNull();
  });

  it("leaves a signed-out visitor where the router put them on a 401", async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const auth = useAuthStore();
    auth.ready = true;

    const router = testRouter();
    router.push("/credentials");
    await router.isReady();
    mount(App, { global: { plugins: [pinia, router] } });
    await flushPromises();

    reportApiError(new ApiError(401, "unauthorized", true));
    await flushPromises();
    expect(router.currentRoute.value.name).toBe("credentials");
  });
});
