import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import ObjectDetailPanel from "./ObjectDetailPanel.vue";

const fetchDoc = vi.hoisted(() => vi.fn());

vi.mock("../../api/dataSource", async () => {
  const actual = await vi.importActual<typeof import("../../api/dataSource")>(
    "../../api/dataSource",
  );
  return {
    ...actual,
    fetchDoc,
  };
});

describe("ObjectDetailPanel", () => {
  beforeEach(() => {
    fetchDoc.mockReset();
  });

  it("renders configured fields and redacts sensitive values", async () => {
    fetchDoc.mockResolvedValue({
      name: "api",
      status: "Running",
      token: "secret",
    });
    const wrapper = mount(ObjectDetailPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "x.object" },
        config: {
          rawToggle: true,
          sections: [
            {
              title: "Summary",
              fields: [
                { key: "name", label: "Name", copy: true },
                { key: "status", label: "Status", type: "badge" },
                { key: "token", label: "Token", redacted: true },
              ],
            },
          ],
        },
      },
      global: {
        stubs: {
          CodeTextEditor: true,
          AppIcon: true,
        },
      },
    });
    await flushPromises();

    expect(fetchDoc).toHaveBeenCalledWith(
      "c1",
      { routeId: "x.object" },
      { resource: undefined },
    );
    expect(wrapper.text()).toContain("Summary");
    expect(wrapper.text()).toContain("api");
    expect(wrapper.text()).toContain("Running");
    expect(wrapper.text()).toContain("********");
    expect(wrapper.text()).not.toContain("secret");
  });

  it("reveals a redacted value only through its reveal route", async () => {
    fetchDoc.mockImplementation(async (_c: string, ds: { routeId: string }) =>
      ds.routeId === "x.token.reveal"
        ? { value: "s3cr3t" }
        : { name: "api", token: "********" },
    );
    const wrapper = mount(ObjectDetailPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "x.object", params: { id: "${resource.uid}" } },
        resource: { kind: "k", name: "api", uid: "u1" },
        config: {
          sections: [
            {
              fields: [
                {
                  key: "token",
                  label: "Token",
                  redacted: true,
                  reveal: "x.token.reveal",
                },
              ],
            },
          ],
        },
      },
      global: { stubs: { CodeTextEditor: true, AppIcon: true } },
    });
    await flushPromises();
    expect(wrapper.text()).not.toContain("s3cr3t");
    await wrapper.get('button[aria-label="Reveal Token"]').trigger("click");
    await flushPromises();
    expect(fetchDoc).toHaveBeenLastCalledWith(
      "c1",
      { routeId: "x.token.reveal", params: { id: "${resource.uid}" } },
      expect.objectContaining({
        resource: expect.objectContaining({ uid: "u1" }),
      }),
    );
    expect(wrapper.text()).toContain("s3cr3t");
  });

  it("copies a value and announces it to screen readers", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(window.navigator, "clipboard", {
      value: { writeText },
      configurable: true,
    });
    fetchDoc.mockResolvedValue({ name: "api" });
    const wrapper = mount(ObjectDetailPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "x.object" },
        config: {
          sections: [{ fields: [{ key: "name", label: "Name", copy: true }] }],
        },
      },
      global: { stubs: { CodeTextEditor: true, AppIcon: true } },
    });
    await flushPromises();
    await wrapper.get('button[aria-label="Copy Name"]').trigger("click");
    await flushPromises();
    expect(writeText).toHaveBeenCalledWith("api");
    expect(wrapper.get('[aria-live="polite"]').text()).toBe(
      "Copied to clipboard",
    );
    Reflect.deleteProperty(window.navigator, "clipboard");
  });

  it("renders generic usage fields with used and total values", async () => {
    fetchDoc.mockResolvedValue({
      memPct: 14.72,
      mem: 2534030705,
      maxmem: 17179869184,
    });
    const wrapper = mount(ObjectDetailPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "x.object" },
        config: {
          sections: [
            {
              title: "Runtime",
              fields: [
                {
                  key: "memPct",
                  label: "Memory usage",
                  type: "percent",
                  usage: {
                    percentKey: "memPct",
                    usedKey: "mem",
                    totalKey: "maxmem",
                    usedType: "bytes",
                    totalType: "bytes",
                  },
                },
              ],
            },
          ],
        },
      },
      global: {
        stubs: {
          CodeTextEditor: true,
          AppIcon: true,
        },
      },
    });
    await flushPromises();

    expect(wrapper.text()).toContain("Memory usage");
    expect(wrapper.text()).toContain("14.7%");
    expect(wrapper.text()).toContain("2.4 GiB");
    expect(wrapper.text()).toContain("16.0 GiB");
    const progress = wrapper.findComponent({ name: "ProgressBar" });
    expect(progress.exists()).toBe(true);
    expect(progress.props("pt")).toMatchObject({
      value: expect.stringContaining("h-full"),
    });
  });

  it("does not render zero totals as capacity", async () => {
    fetchDoc.mockResolvedValue({
      memPct: 0,
      mem: 53896806,
      maxmem: 0,
    });
    const wrapper = mount(ObjectDetailPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "x.object" },
        config: {
          sections: [
            {
              title: "Runtime",
              fields: [
                {
                  key: "memPct",
                  label: "Memory usage",
                  type: "percent",
                  usage: {
                    percentKey: "memPct",
                    usedKey: "mem",
                    totalKey: "maxmem",
                    usedType: "bytes",
                    totalType: "bytes",
                  },
                },
              ],
            },
          ],
        },
      },
      global: {
        stubs: {
          CodeTextEditor: true,
          AppIcon: true,
        },
      },
    });
    await flushPromises();

    expect(wrapper.text()).toContain("51.4 MiB");
    expect(wrapper.text()).not.toContain("of 0 B");
    expect(wrapper.text()).not.toContain("0.0%");
  });

  it("keeps existing fields visible during refresh", async () => {
    let resolveRefresh:
      | ((value: { name: string; status: string }) => void)
      | undefined;
    fetchDoc
      .mockResolvedValueOnce({ name: "api", status: "Running" })
      .mockReturnValueOnce(
        new Promise((resolve) => {
          resolveRefresh = resolve;
        }),
      );

    const wrapper = mount(ObjectDetailPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "x.object" },
        config: {
          sections: [
            {
              fields: [
                { key: "name", label: "Name" },
                { key: "status", label: "Status" },
              ],
            },
          ],
        },
      },
      global: { stubs: { AppIcon: true } },
    });
    await flushPromises();

    await wrapper
      .findAll("button")
      .find((button) => button.text().includes("Refresh"))!
      .trigger("click");
    await flushPromises();

    expect(wrapper.find('[data-test="skeleton-list"]').exists()).toBe(false);
    expect(wrapper.text()).toContain("api");
    expect(wrapper.text()).toContain("Running");

    resolveRefresh?.({ name: "api-v2", status: "Ready" });
    await flushPromises();

    expect(wrapper.text()).toContain("api-v2");
    expect(wrapper.text()).toContain("Ready");
  });

  it("does not reset when only unused backing row fields change", async () => {
    fetchDoc.mockResolvedValue({ name: "api", status: "Running" });

    const wrapper = mount(ObjectDetailPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "x.object" },
        record: { status: "Running" },
        config: {
          sections: [
            {
              fields: [
                { key: "name", label: "Name" },
                { key: "status", label: "Status" },
              ],
            },
          ],
        },
      },
      global: { stubs: { AppIcon: true } },
    });
    await flushPromises();

    fetchDoc.mockClear();
    await wrapper.setProps({ record: { status: "Succeeded" } });
    await flushPromises();

    expect(fetchDoc).not.toHaveBeenCalled();
    expect(wrapper.find('[data-test="skeleton-list"]').exists()).toBe(false);
    expect(wrapper.text()).toContain("api");
    expect(wrapper.text()).toContain("Running");
  });

  it("reloads when a backing row change alters source params", async () => {
    fetchDoc
      .mockResolvedValueOnce({ name: "api", status: "Running" })
      .mockResolvedValueOnce({ name: "worker", status: "Running" });

    const wrapper = mount(ObjectDetailPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "x.object", params: { name: "${record.name}" } },
        record: { name: "api" },
        config: {
          sections: [
            {
              fields: [
                { key: "name", label: "Name" },
                { key: "status", label: "Status" },
              ],
            },
          ],
        },
      },
      global: { stubs: { AppIcon: true } },
    });
    await flushPromises();

    await wrapper.setProps({ record: { name: "worker" } });
    await flushPromises();

    expect(fetchDoc).toHaveBeenCalledTimes(2);
    expect(wrapper.text()).toContain("worker");
  });
});
