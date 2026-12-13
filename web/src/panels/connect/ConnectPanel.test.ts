import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { defineComponent, ref } from "vue";
import Button from "primevue/button";
import { installFetch } from "@/test/fetchMock";
import ConnectPanel from "./ConnectPanel.vue";
import type { ConnectionSummary } from "@/types/projection";

const direct: ConnectionSummary = {
  id: "c1",
  name: "prod-web",
  protocol: "ssh",
  transport: "direct",
};
const agent: ConnectionSummary = {
  id: "edge",
  name: "edge-docker",
  protocol: "docker",
  transport: "agent",
};

function connectBtn(w: ReturnType<typeof mount>) {
  return w.findAllComponents(Button).find((b) => b.text().includes("Connect"));
}
function connectDisabled(w: ReturnType<typeof mount>): boolean {
  const el = connectBtn(w)?.find("button").element as
    HTMLButtonElement | undefined;
  return el?.disabled ?? false;
}

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("ConnectPanel", () => {
  beforeEach(() => {
    installFetch((url) => {
      if (url.includes("/agent/state")) return { body: { status: "pending" } };
      return { body: {} };
    });
  });

  it("direct connection: Connect is enabled without fetching raw config", async () => {
    const calls: string[] = [];
    vi.unstubAllGlobals();
    installFetch((url) => {
      calls.push(url);
      if (url.includes("/agent/state")) return { body: { status: "pending" } };
      return { body: {} };
    });
    const w = mount(ConnectPanel, {
      props: { connectionId: "c1", connection: direct },
    });
    await flushPromises();
    expect(w.text()).not.toContain("Agent");
    expect(w.text()).not.toContain("Direct connection");
    expect(w.text()).not.toContain("Credential id");
    expect(calls.some((url) => url.match(/\/connections\/[^/]+$/))).toBe(false);
    expect(connectDisabled(w)).toBe(false);
    await connectBtn(w)?.trigger("click");
    expect(w.emitted("connect")).toBeTruthy();
  });

  it("agent: shows a neutral checking state before the first state resolves (no flash)", () => {
    const w = mount(ConnectPanel, {
      props: { connectionId: "edge", connection: agent },
    });
    // Synchronously after mount the first /agent/state hasn't resolved yet.
    expect(w.text()).toContain("Checking agent");
    expect(w.text()).not.toContain("Waiting for agent");
    expect(
      w
        .findAllComponents(Button)
        .find((b) => b.text().includes("Set up agent")),
    ).toBeFalsy();
    w.unmount();
  });

  it("agent offline: Connect is gated and Set up agent enrolls", async () => {
    const w = mount(ConnectPanel, {
      props: { connectionId: "edge", connection: agent },
    });
    await flushPromises();
    expect(w.text()).toContain("Waiting for agent");
    expect(connectDisabled(w)).toBe(true);
    const setup = w
      .findAllComponents(Button)
      .find((b) => b.text().includes("Set up agent"));
    expect(setup).toBeTruthy();
    await setup?.trigger("click");
    expect(w.emitted("enroll")).toBeTruthy();
  });

  it("agent online: Connect becomes enabled", async () => {
    let calls = 0;
    installFetch((url) => {
      if (url.includes("/agent/state")) {
        calls++;
        return { body: { status: calls <= 1 ? "pending" : "online" } };
      }
      return { body: {} };
    });
    vi.useFakeTimers();
    const w = mount(ConnectPanel, {
      props: { connectionId: "edge", connection: agent },
    });
    await flushPromises();
    expect(connectDisabled(w)).toBe(true);
    await vi.advanceTimersByTimeAsync(2000);
    await flushPromises();
    expect(w.text()).toContain("Agent connected");
    expect(connectDisabled(w)).toBe(false);
    w.unmount();
  });

  it("agent offline after being online disables Connect again", async () => {
    let calls = 0;
    installFetch((url) => {
      if (url.includes("/agent/state")) {
        calls++;
        return {
          body: { status: calls <= 1 ? "online" : "offline" },
        };
      }
      return { body: {} };
    });
    vi.useFakeTimers();

    const w = mount(ConnectPanel, {
      props: { connectionId: "edge", connection: agent },
    });
    await flushPromises();
    expect(w.text()).toContain("Agent connected");
    expect(connectDisabled(w)).toBe(false);

    await vi.advanceTimersByTimeAsync(2000);
    await flushPromises();
    expect(w.text()).toContain("Agent offline");
    expect(connectDisabled(w)).toBe(true);
    w.unmount();
  });

  it("shows the backend connect error inline", () => {
    const w = mount(ConnectPanel, {
      props: {
        connectionId: "c1",
        connection: direct,
        errorMessage: "ssh: unable to authenticate",
      },
    });

    expect(w.find('[role="alert"]').text()).toContain("Could not connect");
    expect(w.get("#connect-error-detail").text()).toContain(
      "ssh: unable to authenticate",
    );
  });

  it("explains a classified failure and offers Retry and Edit", async () => {
    const w = mount(ConnectPanel, {
      props: {
        connectionId: "c1",
        connection: direct,
        errorMessage: "dial tcp 127.0.0.1:1: connect: connection refused",
        errorCause: "refused",
        canEdit: true,
      },
    });
    const alert = w.get('[data-test="connect-error"]');
    expect(alert.text()).toContain("Connection refused");
    expect(alert.text()).toMatch(/port/);
    expect(w.get("#connect-error-detail").text()).not.toContain("unavailable:");
    expect(w.get('[data-test="connect-button"]').text()).toContain("Retry");
    await w.get('[data-test="edit-connection"]').trigger("click");
    expect(w.emitted("edit")).toHaveLength(1);
  });

  it("warns before connecting to production", () => {
    const w = mount(ConnectPanel, {
      props: {
        connectionId: "c1",
        connection: { ...direct, environment: "prod" },
      },
    });
    expect(w.text()).toContain("Production environment");
    expect(w.text()).toContain("PROD");
  });

  it("stops polling an old agent connection when the panel is reused", async () => {
    const calls: string[] = [];
    installFetch((url) => {
      if (url.includes("/agent/state")) {
        calls.push(url);
        return { body: { status: "pending" } };
      }
      return { body: {} };
    });
    vi.useFakeTimers();

    const w = mount(ConnectPanel, {
      props: { connectionId: "edge", connection: agent },
    });
    await flushPromises();
    expect(calls).toHaveLength(1);

    await w.setProps({ connectionId: "c1", connection: direct });
    await flushPromises();
    await vi.advanceTimersByTimeAsync(4000);
    await flushPromises();

    expect(calls).toHaveLength(1);
    w.unmount();
  });

  it("pauses agent polling while deactivated under KeepAlive", async () => {
    const calls: string[] = [];
    installFetch((url) => {
      if (url.includes("/agent/state")) {
        calls.push(url);
        return { body: { status: "pending" } };
      }
      return { body: {} };
    });
    vi.useFakeTimers();

    const Host = defineComponent({
      components: { ConnectPanel },
      setup() {
        const show = ref(true);
        return { show, agent };
      },
      template:
        "<KeepAlive><ConnectPanel v-if='show' connection-id='edge' :connection='agent' /></KeepAlive>",
    });
    const w = mount(Host);
    await flushPromises();
    expect(calls).toHaveLength(1);

    w.vm.show = false;
    await flushPromises();
    await vi.advanceTimersByTimeAsync(4000);
    await flushPromises();
    expect(calls).toHaveLength(1);

    w.vm.show = true;
    await flushPromises();
    expect(calls).toHaveLength(2);

    w.unmount();
  });

  it("shows a pending trust challenge and emits the fingerprint the user saw", async () => {
    const trust = {
      field: "tls_fingerprint",
      value: "SHA256:AB:CD",
      kind: "certificate",
      subject: "CN=rdp",
    };
    const w = mount(ConnectPanel, {
      props: {
        connectionId: "c1",
        connection: { ...direct, canManage: true },
        errorMessage: "server certificate is not trusted yet",
        trust,
      },
    });
    await flushPromises();
    expect(w.text()).toContain("Verify the server certificate");
    expect(w.find("[data-testid=trust-fingerprint]").text()).toBe(trust.value);
    expect(w.text()).not.toContain("Could not connect");
    const button = w
      .findAllComponents(Button)
      .find((b) => b.text().includes("Trust and connect"));
    await button?.trigger("click");
    expect(w.emitted("trust")).toEqual([[trust.value]]);
  });

  it("warns loudly when a pinned identity changed and hides trust from non-owners", async () => {
    const w = mount(ConnectPanel, {
      props: {
        connectionId: "c1",
        connection: { ...direct, canManage: false },
        trust: {
          field: "tls_fingerprint",
          value: "SHA256:EF",
          kind: "certificate",
          mismatch: true,
        },
      },
    });
    await flushPromises();
    expect(w.text()).toContain("Server identity changed");
    expect(w.text()).toContain("This may be an attack");
    expect(w.text()).toContain("Ask the connection owner");
    expect(
      w.findAllComponents(Button).some((b) => b.text().includes("Trust")),
    ).toBe(false);
  });

  it("shows the pinned and presented host keys and a deliberate trust path", async () => {
    const w = mount(ConnectPanel, {
      props: {
        connectionId: "c1",
        connection: { ...direct, canManage: true },
        canEdit: true,
        errorMessage: "server host key changed",
        errorCause: "untrusted",
        trust: {
          field: "host_key",
          value: "SHA256:new",
          expected: "SHA256:old",
          kind: "host key",
          mismatch: true,
        },
      },
    });
    await flushPromises();
    expect(w.find('[data-testid="trust-expected"]').text()).toBe("SHA256:old");
    expect(w.find('[data-testid="trust-fingerprint"]').text()).toBe(
      "SHA256:new",
    );
    expect(w.text()).not.toContain("Authentication failed");
    const trust = w
      .findAllComponents(Button)
      .find((b) => b.text().includes("Trust the new host key"));
    expect(trust).toBeTruthy();
    await trust!.trigger("click");
    expect(w.emitted("trust")?.[0]).toEqual(["SHA256:new"]);
  });

  it("offers nothing to compare when the pinned key type is gone", async () => {
    const w = mount(ConnectPanel, {
      props: {
        connectionId: "c1",
        connection: { ...direct, canManage: true },
        canEdit: true,
        errorMessage: "server host key changed",
        errorCause: "untrusted",
        trust: {
          field: "host_key",
          value: "",
          expected: "SHA256:old",
          kind: "host key",
          mismatch: true,
          description: "Compare this fingerprint with that key on the server",
        },
      },
    });
    await flushPromises();
    expect(w.text()).toContain("no longer offers");
    expect(w.text()).not.toContain("Compare this fingerprint");
    expect(
      w.findAllComponents(Button).some((b) => b.text().includes("Trust")),
    ).toBe(false);
  });
});
