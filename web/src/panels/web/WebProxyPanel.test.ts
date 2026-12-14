import { flushPromises, mount } from "@vue/test-utils";
import { defineComponent, h, KeepAlive, nextTick, ref } from "vue";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import WebProxyPanel from "./WebProxyPanel.vue";
import WebProxyStage from "./WebProxyStage.vue";
import {
  disposeWebProxyConnection,
  disposeWebProxyStage,
  registerWebProxyPanel,
  webProxyStageEntries,
} from "./webProxyStage";

const mint = vi.hoisted(() => vi.fn());
vi.mock("@/api/proxy", () => ({ openProxySession: mint }));

let minted = 0;
function proxyLink(connectionId: string, path: string) {
  minted += 1;
  return {
    url: `http://proxy.test/__shellcn/proxy-auth?next=${encodeURIComponent(
      `/api/connections/${encodeURIComponent(connectionId)}/proxy${path}`,
    )}`,
    code: `code-${minted}`,
  };
}

function ready(
  source: Window | null | undefined,
  origin = "http://proxy.test",
) {
  window.dispatchEvent(
    new MessageEvent("message", {
      source,
      origin,
      data: { type: "shellcn.proxy-auth.ready" },
    }),
  );
}

function mountPanel(config: Record<string, unknown> = {}) {
  return mount(WebProxyPanel, {
    attachTo: document.body,
    props: { connectionId: "conn/1", config },
    global: {
      stubs: {
        AppIcon: true,
      },
    },
  });
}

describe("WebProxyPanel", () => {
  beforeEach(() => {
    minted = 0;
    mint.mockReset();
    mint.mockImplementation(async (id: string, path: string) =>
      proxyLink(id, path),
    );
  });

  afterEach(() => {
    disposeWebProxyStage();
  });

  it("loads the frame from the proxy origin, with no code in its URL", async () => {
    mount(WebProxyStage);
    mountPanel({ path: "/workspace/?q=one#files" });
    await flushPromises();

    expect(mint).toHaveBeenCalledWith("conn/1", "/workspace/?q=one#files");
    const iframe = document.body.querySelector("iframe");
    expect(iframe?.getAttribute("src")).toBe(
      `http://proxy.test/__shellcn/proxy-auth?next=${encodeURIComponent(
        "/api/connections/conn%2F1/proxy/workspace/?q=one#files",
      )}`,
    );
    expect(iframe?.getAttribute("title")).toBe("Proxied web surface");
  });

  it("hands the code only to its own frame on the proxy origin", async () => {
    mount(WebProxyStage);
    mountPanel({ path: "/app" });
    await flushPromises();
    const frame = document.body.querySelector("iframe")!.contentWindow!;
    const post = vi.spyOn(frame, "postMessage").mockImplementation(() => {});
    const other = document.createElement("iframe");
    document.body.append(other);

    ready(other.contentWindow);
    ready(frame, "http://evil.test");
    expect(post).not.toHaveBeenCalled();

    ready(frame);
    ready(frame);
    expect(post).toHaveBeenCalledOnce();
    expect(post).toHaveBeenCalledWith(
      { type: "shellcn.proxy-auth.code", code: "code-1" },
      "http://proxy.test",
    );
    other.remove();
  });

  it("rejects paths outside the connection proxy mount", async () => {
    mount(WebProxyStage);
    const wrapper = mountPanel({ path: "//example.test/" });
    await flushPromises();

    expect(mint).not.toHaveBeenCalled();
    expect(document.body.querySelector("iframe")).toBeNull();
    expect(wrapper.text()).toContain("invalid proxy path");
  });

  it("shows an actionable error when the link cannot be opened", async () => {
    mint.mockRejectedValueOnce(new Error("forbidden"));
    mount(WebProxyStage);
    const wrapper = mountPanel({ path: "/app" });
    await flushPromises();

    expect(document.body.querySelector("iframe")).toBeNull();
    expect(wrapper.text()).toContain("Could not open this app: forbidden");
  });

  it("opens a fresh code when the frame is reloaded", async () => {
    mount(WebProxyStage);
    const wrapper = mountPanel({ path: "/app" });
    await flushPromises();
    const first = document.body.querySelector("iframe");

    await wrapper.get("button[aria-label='Reload']").trigger("click");
    await flushPromises();

    expect(mint).toHaveBeenCalledTimes(2);
    const second = document.body.querySelector("iframe");
    expect(second).not.toBe(first);
    const post = vi
      .spyOn(second!.contentWindow!, "postMessage")
      .mockImplementation(() => {});
    ready(second!.contentWindow);
    expect(post).toHaveBeenCalledWith(
      { type: "shellcn.proxy-auth.code", code: "code-2" },
      "http://proxy.test",
    );
  });

  it("uses a conservative sandbox unless capabilities opt in", async () => {
    mount(WebProxyStage);
    mountPanel();
    await flushPromises();

    const iframe = document.body.querySelector("iframe");
    expect(iframe?.getAttribute("sandbox")).toBe(
      "allow-scripts allow-same-origin allow-forms allow-modals",
    );
    expect(iframe?.getAttribute("allow")).toBeNull();
  });

  it("maps declared capabilities to iframe policies", async () => {
    mount(WebProxyStage);
    mountPanel({
      capabilities: ["clipboard", "downloads", "fullscreen", "popups"],
      ariaLabel: "Workspace",
    });
    await flushPromises();

    const iframe = document.body.querySelector("iframe");
    expect(iframe?.getAttribute("sandbox")).toContain("allow-downloads");
    expect(iframe?.getAttribute("sandbox")).toContain("allow-popups");
    expect(iframe?.getAttribute("allow")).toBe(
      "clipboard-read; clipboard-write; fullscreen",
    );
    expect(iframe?.getAttribute("title")).toBe("Workspace");
    expect(iframe?.getAttribute("referrerpolicy")).toBe("no-referrer");
    expect(iframe?.hasAttribute("allowfullscreen")).toBe(false);
  });

  it("opens the proxied URL in a new tab when enabled", async () => {
    mount(WebProxyStage);
    const tab = document.createElement("iframe");
    document.body.append(tab);
    const post = vi
      .spyOn(tab.contentWindow!, "postMessage")
      .mockImplementation(() => {});
    const open = vi.spyOn(window, "open").mockReturnValue(tab.contentWindow);
    const wrapper = mountPanel({ path: "/app", openExternal: true });
    await flushPromises();

    await wrapper.get("button[aria-label='Open in new tab']").trigger("click");
    await flushPromises();

    expect(mint).toHaveBeenCalledTimes(2);
    expect(open).toHaveBeenCalledWith(
      expect.stringContaining("/__shellcn/proxy-auth?next="),
      "_blank",
    );
    ready(tab.contentWindow);
    expect(post).toHaveBeenCalledWith(
      { type: "shellcn.proxy-auth.code", code: "code-2" },
      "http://proxy.test",
    );
    open.mockRestore();
    tab.remove();
  });

  it("hides the inline toolbar when disabled by panel config", async () => {
    mount(WebProxyStage);
    const wrapper = mountPanel({ path: "/app", inlineToolbar: false });
    await nextTick();

    expect(wrapper.find("button[aria-label='Reload']").exists()).toBe(false);
    expect(
      wrapper.find('[data-test="web-proxy-panel-placeholder"]').exists(),
    ).toBe(true);
  });

  it("keeps the same iframe mounted when KeepAlive deactivates the panel", async () => {
    const Harness = defineComponent({
      setup() {
        const show = ref(true);
        return { show };
      },
      render() {
        return h("div", [
          h(WebProxyStage),
          h(KeepAlive, () =>
            this.show
              ? h(WebProxyPanel, {
                  connectionId: "conn/1",
                  panelKey: "conn/1:web",
                  config: { path: "/workspace/" },
                })
              : null,
          ),
        ]);
      },
    });
    const wrapper = mount(Harness, { attachTo: document.body });
    await flushPromises();

    const firstIframe = document.body.querySelector("iframe");
    expect(firstIframe).toBeTruthy();

    wrapper.vm.show = false;
    await nextTick();
    const hiddenIframe = document.body.querySelector("iframe");
    expect(hiddenIframe).toBe(firstIframe);
    expect(
      document.body.querySelector<HTMLElement>(
        '[data-test="web-proxy-stage-entry"]',
      )?.style.visibility,
    ).toBe("hidden");

    wrapper.vm.show = true;
    await nextTick();
    expect(document.body.querySelector("iframe")).toBe(firstIframe);
  });

  it("disposes only staged iframes for a disconnected connection", async () => {
    mount(WebProxyStage);
    registerWebProxyPanel({
      key: "c1:web",
      connectionId: "c1",
      config: { path: "/" },
    });
    registerWebProxyPanel({
      key: "c2:web",
      connectionId: "c2",
      config: { path: "/" },
    });
    await flushPromises();

    disposeWebProxyConnection("c1");
    await nextTick();

    expect(webProxyStageEntries.value.map((entry) => entry.key)).toEqual([
      "c2:web",
    ]);
    expect(document.body.querySelectorAll("iframe")).toHaveLength(1);
  });
});
