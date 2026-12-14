import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { installFetch } from "@/test/fetchMock";
import CredentialFormDialog from "@/components/CredentialFormDialog.vue";
import CredentialSelect from "./CredentialSelect.vue";

const credentialKinds = [
  {
    kind: "ssh_private_key",
    label: "SSH private key",
    fields: [
      {
        key: "username",
        label: "Username",
        type: "text",
        required: true,
        public: true,
      },
      {
        key: "private_key",
        label: "Private key",
        type: "textarea",
        required: true,
        secret: true,
      },
    ],
    compatibleProtocols: ["ssh", "sftp"],
  },
  {
    kind: "ssh_password",
    label: "SSH password",
    fields: [
      {
        key: "username",
        label: "Username",
        type: "text",
        required: true,
        public: true,
      },
      {
        key: "password",
        label: "Password",
        type: "password",
        required: true,
        secret: true,
      },
    ],
    compatibleProtocols: ["ssh", "sftp"],
  },
  {
    kind: "tls_client_cert",
    label: "TLS client certificate",
    fields: [
      {
        key: "certificate",
        label: "Client certificate",
        type: "textarea",
        required: true,
        secret: true,
      },
      {
        key: "private_key",
        label: "Private key",
        type: "textarea",
        required: true,
        secret: true,
      },
    ],
    compatibleProtocols: ["postgresql"],
  },
  {
    kind: "db_password",
    label: "Database password",
    fields: [
      {
        key: "username",
        label: "Database user",
        type: "text",
        public: true,
      },
      {
        key: "password",
        label: "Password",
        type: "password",
        required: true,
        secret: true,
      },
    ],
    compatibleProtocols: ["postgresql"],
  },
];

beforeEach(() => {
  setActivePinia(createPinia());
  installFetch((url) => {
    if (url.includes("/credential-kinds")) return { body: credentialKinds };
    if (url.includes("/credentials")) return { body: [] };
    return { body: {} };
  });
});
afterEach(() => vi.unstubAllGlobals());

describe("CredentialSelect", () => {
  it("loads selectable credentials using the manifest selector kind and protocol", async () => {
    const calls: string[] = [];
    vi.unstubAllGlobals();
    installFetch((url) => {
      calls.push(url);
      if (url.includes("/credential-kinds")) return { body: credentialKinds };
      if (url.includes("/credentials")) return { body: [] };
      return { body: {} };
    });

    mount(CredentialSelect, {
      props: {
        protocol: "ssh",
        selector: {
          kind: "ssh_private_key",
          protocols: ["ssh"],
        },
      },
    });
    await flushPromises();

    const credentialCall = calls.find((url) => url.includes("/credentials?"));
    expect(credentialCall).toContain("kind=ssh_private_key");
    expect(credentialCall).toContain("protocol=ssh");
  });

  it("reloads selectable credentials when the selected protocol changes", async () => {
    const calls: string[] = [];
    vi.unstubAllGlobals();
    installFetch((url) => {
      calls.push(url);
      if (url.includes("/credentials")) return { body: [] };
      return { body: {} };
    });

    const wrapper = mount(CredentialSelect, {
      props: {
        protocol: "ssh",
        selector: {
          kind: "ssh_password",
          protocols: ["ssh", "sftp"],
        },
      },
    });
    await flushPromises();
    await wrapper.setProps({ protocol: "sftp" });
    await flushPromises();

    const credentialCalls = calls.filter((url) =>
      url.includes("/credentials?"),
    );
    expect(credentialCalls.at(-1)).toContain("protocol=sftp");
  });

  it("opens one create dialog scoped to the manifest selector", async () => {
    const wrapper = mount(CredentialSelect, {
      props: {
        protocol: "ssh",
        selector: {
          kind: "ssh_private_key",
          protocols: ["ssh"],
        },
      },
    });
    await flushPromises();

    expect(wrapper.text()).toContain("New credential");
    expect(wrapper.text()).not.toContain("New ssh private key");
    expect(wrapper.text()).not.toContain("New ssh password");

    await wrapper.find("button").trigger("click");
    await flushPromises();

    const dialog = wrapper.findComponent(CredentialFormDialog);
    expect(dialog.props("selector")).toMatchObject({
      kind: "ssh_private_key",
      protocols: ["ssh"],
    });
    expect(dialog.props("protocol")).toBe("ssh");
  });

  it("labels credential choices with credential kind display names", async () => {
    vi.unstubAllGlobals();
    installFetch((url) => {
      if (url.includes("/credential-kinds")) return { body: credentialKinds };
      if (url.includes("/credentials")) {
        return {
          body: [
            {
              id: "db-pw",
              name: "database prod",
              kind: "db_password",
              values: { username: "app" },
            },
            {
              id: "db-cert",
              name: "database cert",
              kind: "db_password",
            },
          ],
        };
      }
      return { body: {} };
    });

    const wrapper = mount(CredentialSelect, {
      props: {
        protocol: "postgresql",
        selector: {
          kind: "db_password",
          protocols: ["postgresql"],
        },
      },
    });
    await flushPromises();

    const select = wrapper.findComponent({ name: "Select" });
    expect(select.props("options")).toEqual([
      {
        value: "db-pw",
        label: "database prod · Database password (app)",
      },
      {
        value: "db-cert",
        label: "database cert · Database password",
      },
    ]);
  });

  it("shows an unreadable configured credential as replace-only", async () => {
    const wrapper = mount(CredentialSelect, {
      props: {
        protocol: "ssh",
        selector: {
          kind: "ssh_password",
          protocols: ["ssh"],
        },
        state: { state: "set", readable: false },
      },
    });
    await flushPromises();

    expect(wrapper.text()).toContain("Credential configured");
    expect(wrapper.text()).toContain("Replace");
    expect(wrapper.findComponent({ name: "Select" }).exists()).toBe(false);

    await wrapper.find("button").trigger("click");
    await flushPromises();

    expect(wrapper.emitted("update:modelValue")?.[0]).toEqual([""]);
    expect(wrapper.findComponent({ name: "Select" }).exists()).toBe(true);
  });
  it("holds several credentials of a multiple selector and says how many are hidden", async () => {
    vi.unstubAllGlobals();
    installFetch((url) => {
      if (url.includes("/credential-kinds")) return { body: credentialKinds };
      if (url.includes("/credentials"))
        return {
          body: [
            { id: "c1", name: "hub", kind: "ssh_password" },
            { id: "c2", name: "ghcr", kind: "ssh_password" },
          ],
        };
      return { body: {} };
    });
    const wrapper = mount(CredentialSelect, {
      props: {
        selector: { kind: "ssh_password", multiple: true },
        modelValue: ["c1"],
        state: { state: "set", readable: false, hidden: 2 },
      },
    });
    await flushPromises();

    const multi = wrapper.findComponent({ name: "MultiSelect" });
    expect(multi.exists()).toBe(true);
    expect(wrapper.findComponent({ name: "Select" }).exists()).toBe(false);
    expect(multi.props("modelValue")).toEqual(["c1"]);
    expect(wrapper.text()).toContain(
      "2 more credentials you cannot see are kept.",
    );
    expect(wrapper.text()).not.toContain("Credential configured");

    multi.vm.$emit("update:modelValue", ["c1", "c2"]);
    expect(wrapper.emitted("update:modelValue")?.[0]).toEqual([["c1", "c2"]]);

    await wrapper.findAll("button").at(-1)!.trigger("click");
    await flushPromises();
    wrapper.findComponent(CredentialFormDialog).vm.$emit("saved", { id: "c3" });
    await flushPromises();
    expect(wrapper.emitted("update:modelValue")?.at(-1)).toEqual([
      ["c1", "c3"],
    ]);
  });
});
