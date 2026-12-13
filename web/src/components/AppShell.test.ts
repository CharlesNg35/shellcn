import { defineComponent, onMounted, onUnmounted } from "vue";
import { mount, flushPromises } from "@vue/test-utils";
import { createMemoryHistory, createRouter } from "vue-router";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { installFetch } from "../test/fetchMock";
import { useDesktopViewport } from "../test/viewport";
import { useAuthStore } from "../stores/auth";
import { usePreferencesState } from "../stores/preferences";
import AppShell from "./AppShell.vue";

beforeEach(() => {
  useDesktopViewport();
  setActivePinia(createPinia());
  const auth = useAuthStore();
  auth.user = { id: "u", username: "op", roles: ["viewer"] };
  auth.ready = true;
  installFetch((url) => {
    if (url.endsWith("/api/connections")) return { body: [] };
    if (url.endsWith("/api/connection-folders")) return { body: [] };
    return { status: 404, body: { error: "not found" } };
  });
});

describe("AppShell", () => {
  it("keeps the connection search icon vertically anchored to the input", async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        {
          path: "/",
          component: AppShell,
          children: [{ path: "", component: { template: "<div />" } }],
        },
      ],
    });
    await router.push("/");
    await router.isReady();

    const wrapper = mount(
      { template: "<RouterView />" },
      { global: { plugins: [router] } },
    );
    await flushPromises();

    const iconShell = wrapper.get('input[aria-label="Filter connections"]')
      .element.previousElementSibling as HTMLElement;
    expect(iconShell.className).toContain("inset-y-0");
    expect(iconShell.className).toContain("items-center");
    expect(
      wrapper.get('input[aria-label="Filter connections"]').classes(),
    ).toContain("h-9");
    expect(wrapper.find('button[aria-label="Collapse sidebar"]').exists()).toBe(
      true,
    );
  });

  it("rails the sidebar below 1280px unless it is pinned open", async () => {
    useDesktopViewport(1100);
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        {
          path: "/",
          component: AppShell,
          children: [{ path: "", component: { template: "<div />" } }],
        },
      ],
    });
    await router.push("/");
    await router.isReady();
    const wrapper = mount(
      { template: "<RouterView />" },
      { global: { plugins: [router] } },
    );
    await flushPromises();

    expect(wrapper.find('button[aria-label="Expand sidebar"]').exists()).toBe(
      true,
    );
    await wrapper.get('button[aria-label="Expand sidebar"]').trigger("click");
    await wrapper.get('[data-test="sidebar-pin"]').trigger("click");
    expect(usePreferencesState().values.value.sidebarPinned).toBe(true);
    expect(
      (wrapper.get('[data-test="sidebar-wordmark"]').element as HTMLElement)
        .style.display,
    ).toBe("none");
    expect(wrapper.find('a[aria-label="ShellCN"]').exists()).toBe(true);
    expect(wrapper.get('[data-test="app-sidebar"]').classes()).toContain(
      "w-64",
    );
    expect(wrapper.get('[data-test="app-sidebar"]').classes()).not.toContain(
      "absolute",
    );

    await wrapper.get('[data-test="sidebar-pin"]').trigger("click");
    expect(usePreferencesState().values.value.sidebarPinned).toBe(false);
    expect(wrapper.get('[data-test="app-sidebar"]').classes()).toContain(
      "w-14",
    );
    wrapper.unmount();
  });

  it("does not remount the active workspace on query-only navigation", async () => {
    let mounts = 0;
    let unmounts = 0;
    const Probe = defineComponent({
      setup() {
        onMounted(() => {
          mounts += 1;
        });
        onUnmounted(() => {
          unmounts += 1;
        });
      },
      template: "<div data-test='probe' />",
    });
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        {
          path: "/",
          component: AppShell,
          children: [
            {
              path: "c/:id",
              name: "connection",
              component: Probe,
            },
          ],
        },
      ],
    });
    await router.push("/c/a?v=one");
    await router.isReady();

    mount({ template: "<RouterView />" }, { global: { plugins: [router] } });
    await flushPromises();
    expect(mounts).toBe(1);

    await router.push("/c/a?v=two");
    await flushPromises();

    expect(mounts).toBe(1);
    expect(unmounts).toBe(0);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });
});
