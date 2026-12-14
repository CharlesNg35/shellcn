import { mount } from "@vue/test-utils";
import { describe, expect, it, vi } from "vitest";
import PrimeVue from "primevue/config";
import ToastService from "primevue/toastservice";
import AiMarkdown from "./AiMarkdown.vue";

const add = vi.fn();
vi.mock("primevue/usetoast", () => ({ useToast: () => ({ add }) }));

function render(source: string, streaming = false) {
  return mount(AiMarkdown, {
    props: { source, streaming },
    global: { plugins: [PrimeVue, ToastService] },
  });
}

describe("AiMarkdown", () => {
  it("wraps markdown tables in a horizontal overflow container", () => {
    const wrapper = render(
      [
        "| Point | Teaching | References |",
        "| --- | --- | --- |",
        "| A very long point | A very long teaching | https://example.com/a/really/long/reference |",
      ].join("\n"),
    );

    const tableWrapper = wrapper.find(".ai-markdown-table");

    expect(tableWrapper.exists()).toBe(true);
    expect(tableWrapper.find("table").exists()).toBe(true);
  });

  it("renders raw html as text", () => {
    const wrapper = render("Hello <img src=x onerror=alert(1)>");

    expect(wrapper.html()).toContain("Hello");
    expect(wrapper.find("img").exists()).toBe(false);
  });

  it("copies a code block from its copy button and confirms with a toast", async () => {
    const writeText = vi.fn(async () => undefined);
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText },
      configurable: true,
    });
    const wrapper = render("Run:\n\n```sh\necho <hi>\n```\n");

    const button = wrapper.find("button.ai-code-copy");
    expect(button.attributes("aria-label")).toBe("Copy code");
    await button.trigger("click");
    await vi.waitFor(() =>
      expect(writeText).toHaveBeenCalledWith("echo <hi>\n"),
    );
    expect(add).toHaveBeenCalledWith(
      expect.objectContaining({ severity: "success", summary: "Code copied" }),
    );
    expect(button.text()).toBe("Copied");
  });

  it("keeps settled blocks mounted while the tail streams", async () => {
    const wrapper = render("First paragraph.\n\nSecond\n", true);
    const first = wrapper.find(".ai-markdown > div").element;
    const firstParagraph = first.firstElementChild;
    expect(wrapper.findAll(".ai-markdown > div")).toHaveLength(2);

    await wrapper.setProps({
      source: "First paragraph.\n\nSecond grows\n\nThird",
    });
    await vi.waitFor(() =>
      expect(wrapper.findAll(".ai-markdown > div")).toHaveLength(2),
    );
    const blocks = wrapper.findAll(".ai-markdown > div");
    expect(blocks[0].element).toBe(first);
    expect(blocks[0].element.firstElementChild).toBe(firstParagraph);
    expect(blocks).toHaveLength(2);
  });
});
