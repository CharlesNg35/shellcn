import { ROW_LINKS, ROW_REF } from "@/types/projection";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import ObjectDetailPanel from "./ObjectDetailPanel.vue";
import { embeddedKey, provideEmbedded } from "../core/embedded";
import { defineComponent, h } from "vue";
import { createPinia, setActivePinia } from "pinia";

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
    setActivePinia(createPinia());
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
      { inlineErrors: true },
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
      ((value: { name: string; status: string }) => void) | undefined;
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

describe("ObjectDetailPanel density and detail", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    fetchDoc.mockReset();
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-12-12T12:00:00Z"));
  });
  afterEach(() => vi.useRealTimers());

  async function mountWith(record: Record<string, unknown>, fields: unknown[]) {
    fetchDoc.mockResolvedValue(record);
    const wrapper = mount(ObjectDetailPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "x.object" },
        config: { sections: [{ title: "Summary", fields }] },
      },
      global: { stubs: { CodeTextEditor: true, AppIcon: true } },
    });
    await flushPromises();
    return wrapper;
  }

  function row(w: ReturnType<typeof mount>, label: string) {
    return w.findAll("[data-field]").find((r) => r.get("dt").text() === label)!;
  }

  it("lays short properties out in two columns and lets long ones span", async () => {
    const w = await mountWith(
      { name: "web", kind: "pod", labels: { app: "web" }, node: "n1" },
      [
        { key: "name", label: "Name" },
        { key: "kind", label: "Kind" },
        { key: "labels", label: "Labels", type: "json" },
        { key: "node", label: "Node" },
      ],
    );
    expect(w.get("dl").classes()).toContain("@4xl:grid-cols-2");
    expect(row(w, "Name").classes()).not.toContain("@4xl:col-span-2");
    expect(row(w, "Kind").classes()).not.toContain("@4xl:col-span-2");
    expect(row(w, "Labels").classes()).toContain("@4xl:col-span-2");
    // Alone in its row, a short property spans it, so its divider does too.
    expect(row(w, "Node").classes()).toContain("@4xl:col-span-2");
  });

  it("shows an empty badge as a plain dash and colours a state by severity", async () => {
    const w = await mountWith({ state: "running", health: "" }, [
      {
        key: "state",
        label: "State",
        type: "badge",
        severities: { running: "success" },
      },
      { key: "health", label: "Health", type: "badge" },
    ]);
    expect(row(w, "Health").find(".rounded-full").exists()).toBe(false);
    expect(row(w, "Health").get("dd [aria-hidden]").text()).toBe("—");
    expect(row(w, "State").get(".rounded-full").classes().join(" ")).toContain(
      "bg-emerald-100",
    );
  });

  it("shows times as a relative age with the absolute time on hover", async () => {
    const w = await mountWith({ created: "2026-12-12T09:00:00Z" }, [
      { key: "created", label: "Created", type: "datetime" },
    ]);
    const time = row(w, "Created").get("time");
    expect(time.text()).toBe("3 hours ago");
    expect(time.attributes("datetime")).toBe("2026-12-12T09:00:00Z");
    expect(time.attributes("title")).toBe(
      new Date("2026-12-12T09:00:00Z").toLocaleString(),
    );
  });

  it("shows an unset (zero) time as a dash, not two thousand years ago", async () => {
    const w = await mountWith({ finishedAt: "0001-01-01T00:00:00Z" }, [
      { key: "finishedAt", label: "Finished", type: "datetime" },
    ]);
    expect(row(w, "Finished").get("dd [aria-hidden]").text()).toBe("—");
    expect(row(w, "Finished").find("time").exists()).toBe(false);
  });

  it("keeps real old dates, including the Unix epoch, as times", async () => {
    const w = await mountWith(
      {
        born: "1965-04-02",
        seen: "1970-01-01T00:00:00Z",
        first: "0001-01-01",
      },
      [
        { key: "born", label: "Born", type: "datetime" },
        { key: "seen", label: "Seen", type: "datetime" },
        { key: "first", label: "First", type: "datetime" },
      ],
    );
    for (const [label, iso] of [
      ["Born", "1965-04-02"],
      ["Seen", "1970-01-01T00:00:00Z"],
      ["First", "0001-01-01"],
    ]) {
      const dd = row(w, label).get("dd");
      expect(dd.find("[aria-hidden]").exists()).toBe(false);
      expect(dd.get("time").attributes("datetime")).toBe(iso);
      expect(dd.get("time").text()).toMatch(/years ago$/);
    }
  });

  it("turns a related object into a link that opens it", async () => {
    const owner = { kind: "replicaset", name: "web-7c9", uid: "rs1" };
    const w = await mountWith(
      {
        controlledBy: "ReplicaSet/web-7c9",
        [ROW_LINKS]: { controlledBy: owner },
      },
      [{ key: "controlledBy", label: "Controlled by" }],
    );
    const link = row(w, "Controlled by").get("button");
    expect(link.text()).toContain("ReplicaSet/web-7c9");
    await link.trigger("click");
    expect(w.emitted("select")).toEqual([[{ [ROW_REF]: owner }]]);
  });

  it("renders sections flat and without a refresh bar inside a dashboard card", async () => {
    fetchDoc.mockResolvedValue({ version: "28.5" });
    const config = {
      sections: [
        { title: "Engine", fields: [{ key: "version", label: "Version" }] },
      ],
    };
    const opts = (embedded: boolean) => ({
      props: { connectionId: "c1", source: { routeId: "x.info" }, config },
      global: {
        stubs: { CodeTextEditor: true, AppIcon: true },
        provide: embedded ? { [embeddedKey as symbol]: true } : {},
      },
    });
    const card = mount(ObjectDetailPanel, opts(true));
    expect(card.findComponent({ name: "Panel" }).exists()).toBe(false);
    await flushPromises();
    expect(card.find('[data-test="object-detail-flat"]').text()).toContain(
      "28.5",
    );
    expect(card.find('[data-test="object-detail-toolbar"]').exists()).toBe(
      false,
    );
    expect(card.text()).not.toContain("Engine");

    const page = mount(ObjectDetailPanel, opts(false));
    await flushPromises();
    expect(page.find('[data-test="object-detail-toolbar"]').exists()).toBe(
      true,
    );
    expect(page.text()).toContain("Engine");
  });

  it("shows a facts section as one flat strip and leaves reload to the dashboard cell", async () => {
    fetchDoc.mockResolvedValue({ hostname: "web-1", platform: "debian" });
    const host = defineComponent({
      setup() {
        provideEmbedded();
        return () =>
          h(ObjectDetailPanel, {
            connectionId: "c1",
            source: { routeId: "x.object" },
            config: {
              sections: [
                {
                  layout: "facts",
                  fields: [
                    { key: "hostname", label: "Name" },
                    { key: "platform", label: "Platform" },
                  ],
                },
              ],
            },
          });
      },
    });
    const wrapper = mount(host, {
      global: { stubs: { CodeTextEditor: true, AppIcon: true } },
    });
    await flushPromises();
    const facts = wrapper.find('[data-test="object-detail-facts"]');
    expect(facts.exists()).toBe(true);
    expect(facts.text()).toContain("web-1");
    expect(facts.text()).toContain("debian");
    expect(wrapper.text()).not.toContain("Refresh");
  });
});
