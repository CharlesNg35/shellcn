import { ref } from "vue";
import { mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import ProtocolTable from "./ProtocolTable.vue";
import type { ProtocolAdminItem } from "@/types/projection";

const containerWidth = ref(0);
vi.mock("@vueuse/core", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@vueuse/core")>()),
  useElementSize: () => ({ width: containerWidth, height: ref(0) }),
}));

const ssh: ProtocolAdminItem = {
  name: "ssh",
  title: "SSH",
  icon: { type: "lucide", value: "terminal" },
  category: {
    key: "shell",
    label: "Shell",
    order: 1,
    icon: { type: "lucide", value: "terminal" },
  },
  version: "1.0.0",
  transports: ["direct", "agent"],
  capabilities: ["terminal"],
  risks: ["safe"],
  external: false,
  healthy: true,
  availability: "enabled",
};

function mountTable() {
  return mount(ProtocolTable, {
    props: { protocols: [ssh], loading: false, saving: {}, emptyText: "" },
    global: { stubs: { AppIcon: true } },
  });
}

function headers(wrapper: ReturnType<typeof mountTable>): string[] {
  return wrapper.findAll("th").map((th) => th.text());
}

describe("ProtocolTable", () => {
  beforeEach(() => {
    containerWidth.value = 0;
  });

  it("folds the risk badge onto the name line on a narrow container", () => {
    const wrapper = mountTable();
    const risk = wrapper.findAll("th").find((th) => th.text() === "Risk");
    expect(risk?.classes()).toEqual(
      expect.arrayContaining(["hidden", "@3xl:table-cell"]),
    );
    const folded = wrapper.findAll("td:first-child .\\@3xl\\:hidden");
    expect(folded.map((el) => el.text())).toContain("Safe");
  });

  it("keeps availability in its own column on a wide container", async () => {
    containerWidth.value = 900;
    const wrapper = mountTable();
    await wrapper.vm.$nextTick();
    expect(headers(wrapper)).toContain("Availability");
    expect(wrapper.findAll('[aria-label="Availability for SSH"]')).toHaveLength(
      1,
    );
  });

  it("stacks availability under the capabilities on a narrow container", async () => {
    containerWidth.value = 600;
    const wrapper = mountTable();
    await wrapper.vm.$nextTick();
    expect(headers(wrapper)).not.toContain("Availability");
    expect(headers(wrapper)).toContain("Capabilities and availability");
    const select = wrapper.findAll('[aria-label="Availability for SSH"]');
    expect(select).toHaveLength(1);
    const cells = wrapper.findAll("tbody td");
    const capabilities = cells.find((td) => td.text().includes("terminal"));
    expect(
      capabilities?.find('[aria-label="Availability for SSH"]').exists(),
    ).toBe(true);
  });

  it("folds the transports column into the protocol cell on a narrow container", () => {
    const wrapper = mount(ProtocolTable, {
      props: { protocols: [ssh], loading: false, saving: {}, emptyText: "" },
      global: { stubs: { AppIcon: true } },
    });
    const header = wrapper
      .findAll("th")
      .find((th) => th.text() === "Transports");
    expect(header?.classes()).toEqual(
      expect.arrayContaining(["hidden", "@3xl:table-cell"]),
    );
    const folded = wrapper
      .findAll("td .\\@3xl\\:hidden")
      .map((el) => el.text());
    expect(folded.join(" ")).toContain("Direct, Agent");
  });
});
