import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import ObjectDetailFacts from "./ObjectDetailFacts.vue";
import type { ObjectDetailField } from "@/types/projection";

const fields: ObjectDetailField[] = [
  { key: "hostname", label: "Name" },
  { key: "uptimeSeconds", label: "Uptime" },
];
const record = { hostname: "web-1", uptimeSeconds: 3600 };

describe("ObjectDetailFacts", () => {
  it("shows facts plainly while they are current", () => {
    const w = mount(ObjectDetailFacts, {
      props: { fields, record },
      global: { stubs: { AppIcon: true } },
    });
    expect(w.text()).toContain("web-1");
    expect(w.find("[data-stale]").exists()).toBe(false);
    expect(w.find('[data-test="stale-caption"]').exists()).toBe(false);
  });

  it("keeps stale facts readable but muted, with when they were last seen", () => {
    const w = mount(ObjectDetailFacts, {
      props: {
        fields,
        record,
        stale: true,
        staleCaption: "Last seen 3 minutes ago",
      },
      global: { stubs: { AppIcon: true } },
    });
    expect(w.text()).toContain("web-1");
    expect(w.find("[data-stale]").exists()).toBe(true);
    expect(w.find(".opacity-60").text()).toBe("web-1");
    expect(w.get('[data-test="stale-caption"]').text()).toBe(
      "Last seen 3 minutes ago",
    );
  });
});
