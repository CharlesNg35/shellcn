import { afterEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { installFetch } from "@/test/fetchMock";
import type { Schema } from "@/types/projection";
import SchemaForm from "./SchemaForm.vue";

const schema: Schema = {
  groups: [
    {
      name: "Basic",
      fields: [
        { key: "host", label: "Host", type: "text" },
        { key: "port", label: "Port", type: "number" },
        { key: "password", label: "Password", type: "password", secret: true },
        { key: "passphrase", label: "Passphrase", type: "password" },
        { key: "credential", label: "Credential", type: "credential_ref" },
        {
          key: "host_key",
          label: "Pinned host key",
          type: "textarea",
          probe: {
            label: "Fetch host key",
            confirmLabel: "Trust and pin",
            requires: ["host"],
            target: ["host", "port"],
          },
        },
      ],
    },
  ],
};

const probed = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExampleKey";

function dialogButton(text: string): HTMLButtonElement | undefined {
  return [...document.body.querySelectorAll('[role="dialog"] button')].find(
    (b) => b.textContent?.trim() === text,
  ) as HTMLButtonElement | undefined;
}

async function runProbe(
  match: string | undefined,
  pinned: string,
  note?: string,
): Promise<{
  bodies: Record<string, unknown>[];
  text: string;
  buttons: string[];
}> {
  const bodies: Record<string, unknown>[] = [];
  installFetch((_url, init) => {
    bodies.push(JSON.parse(String(init?.body)));
    return {
      body: {
        value: probed,
        match,
        note,
        details: [{ label: "Fingerprint", value: "SHA256:abc" }],
      },
    };
  });
  const w = mount(SchemaForm, {
    attachTo: document.body,
    props: {
      schema,
      protocol: "ssh",
      modelValue: {
        host: "10.0.0.7",
        port: 22,
        password: "pw",
        passphrase: "phrase",
        credential: "cred-1",
        host_key: pinned,
      },
    },
  });
  await flushPromises();
  const fetchButton = w
    .findAll("button")
    .find((b) => b.text().includes("Fetch host key"))!;
  await fetchButton.trigger("click");
  await flushPromises();
  const text =
    document.body.querySelector('[role="dialog"]')?.textContent ?? "";
  const buttons = [
    ...document.body.querySelectorAll('[role="dialog"] button'),
  ].map((b) => b.textContent?.trim() ?? "");
  w.unmount();
  return { bodies, text, buttons };
}

describe("FieldProbe", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("never sends secret, password or credential fields to the probe", async () => {
    const { bodies } = await runProbe("new", "");
    expect(bodies).toHaveLength(1);
    const config = bodies[0].config as Record<string, unknown>;
    expect(config).toMatchObject({ host: "10.0.0.7", port: 22 });
    expect(config).not.toHaveProperty("password");
    expect(config).not.toHaveProperty("passphrase");
    expect(config).not.toHaveProperty("credential");
  });

  it("shows the server's same-key verdict even when the pin is written differently", async () => {
    const { text, buttons } = await runProbe("same", "SHA256:abc");
    expect(text).toContain("matches the key already pinned");
    expect(text).not.toContain("intercepting");
    expect(buttons).toContain("Done");
    expect(buttons).not.toContain("Trust and pin");
  });

  it("shows the plugin's own advice instead of the host-key wording", async () => {
    for (const match of ["new", "same", "changed"]) {
      const { text } = await runProbe(match, probed, "Check each folder.");
      expect(text).toContain("Check each folder.");
      expect(text).not.toMatch(
        /Compare the fingerprint|intercepting|key already/,
      );
    }
  });

  it("warns about a changed key only when the server says it changed", async () => {
    const { text } = await runProbe("changed", probed);
    expect(text).toContain("intercepting");
  });

  it("asks the user to verify a new key and applies it on confirm", async () => {
    installFetch(() => ({ body: { value: probed, match: "new" } }));
    const w = mount(SchemaForm, {
      attachTo: document.body,
      props: { schema, protocol: "ssh", modelValue: { host: "h" } },
    });
    await flushPromises();
    await w
      .findAll("button")
      .find((b) => b.text().includes("Fetch host key"))!
      .trigger("click");
    await flushPromises();
    expect(
      document.body.querySelector('[role="dialog"]')?.textContent,
    ).toContain("Compare the fingerprint");
    expect(dialogButton("Cancel")!.hasAttribute("autofocus")).toBe(true);
    dialogButton("Trust and pin")!.click();
    await flushPromises();
    expect((w.find("textarea").element as HTMLTextAreaElement).value).toBe(
      probed,
    );
    w.unmount();
  });

  it("disables the probe until its required fields are filled", async () => {
    const w = mount(SchemaForm, {
      props: { schema, protocol: "ssh", modelValue: {} },
    });
    await flushPromises();
    const button = w
      .findAll("button")
      .find((b) => b.text().includes("Fetch host key"))!;
    expect(button.attributes("disabled")).toBeDefined();
    expect(w.text()).toContain("Fill in Host first.");
  });
});

describe("a field only its probe fills", () => {
  const pinSchema: Schema = {
    groups: [
      {
        name: "Compose",
        fields: [
          { key: "roots", label: "Roots", type: "textarea" },
          { key: "host", label: "Host", type: "text" },
          {
            key: "pins",
            label: "Root pins",
            type: "textarea",
            probe: {
              label: "Pin roots",
              requires: ["roots"],
              target: ["roots"],
              exclusive: true,
            },
          },
        ],
      },
    ],
  };

  function mountForm() {
    return mount(SchemaForm, {
      attachTo: document.body,
      props: {
        schema: pinSchema,
        protocol: "docker",
        modelValue: { roots: "/srv/stacks", host: "h", pins: "" },
      },
    });
  }

  afterEach(() => {
    document.body.innerHTML = "";
  });

  it("is read-only, so the probe is the only way to set it", async () => {
    installFetch(() => ({ body: [] }));
    const w = mountForm();
    await flushPromises();
    const [roots, pins] = w.findAll("textarea");
    expect(roots!.attributes("readonly")).toBeUndefined();
    expect(pins!.attributes("readonly")).toBeDefined();
    w.unmount();
  });

  it("runs its probe as the next step of a save refused only over it", async () => {
    const bodies: Record<string, unknown>[] = [];
    installFetch((_url, init) => {
      bodies.push(JSON.parse(String(init?.body)));
      return {
        body: {
          value: "/srv/stacks 0:42 /srv/stacks",
          details: [{ label: "/srv/stacks", value: "device 0:42" }],
        },
      };
    });
    const w = mountForm();
    await flushPromises();
    const form = w.vm as unknown as {
      runProbeFor: (
        f: { field: string; path: string; message: string }[],
      ) => boolean;
    };
    expect(
      form.runProbeFor([
        { field: "pins", path: "pins", message: "Pin roots first." },
        { field: "host", path: "host", message: "Bad host." },
      ]),
    ).toBe(false);
    await flushPromises();
    expect(bodies).toHaveLength(0);

    expect(
      form.runProbeFor([
        { field: "pins", path: "pins", message: "Pin roots first." },
      ]),
    ).toBe(true);
    await flushPromises();
    expect(bodies).toEqual([expect.objectContaining({ field: "pins" })]);
    expect(
      document.body.querySelector('[role="dialog"]')?.textContent,
    ).toContain("device 0:42");
    w.unmount();
  });
});
