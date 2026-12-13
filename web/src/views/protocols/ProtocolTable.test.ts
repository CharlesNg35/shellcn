import { mount } from "@vue/test-utils";
import { describe, expect, it } from "vitest";
import ProtocolTable from "./ProtocolTable.vue";
import type { ProtocolAdminItem } from "@/types/projection";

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

describe("ProtocolTable", () => {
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
    const folded = wrapper.find("td .\\@3xl\\:hidden");
    expect(folded.text()).toContain("Direct, Agent");
  });
});
