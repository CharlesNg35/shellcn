import { mount } from "@vue/test-utils";
import { describe, expect, it } from "vitest";
import PluginLoadFailures from "./PluginLoadFailures.vue";

describe("PluginLoadFailures", () => {
  it("names each refused binary with the server's reason", () => {
    const wrapper = mount(PluginLoadFailures, {
      props: {
        failures: [
          {
            file: "shellcn-plugin-consul",
            error:
              'plugin "consul" (shellcn-plugin-consul) was built with ShellCN SDK v0.1.26 (plugin protocol 1); this gateway requires plugin protocol 2',
          },
        ],
      },
    });
    const text = wrapper.text();
    expect(text).toContain("shellcn-plugin-consul was not loaded");
    expect(text).toContain("SDK v0.1.26");
    expect(wrapper.find('[role="alert"]').exists()).toBe(true);
  });

  it("renders nothing without failures", () => {
    const wrapper = mount(PluginLoadFailures, { props: { failures: [] } });
    expect(wrapper.find("ul").exists()).toBe(false);
  });
});
