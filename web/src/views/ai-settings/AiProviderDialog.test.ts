import { describe, it, expect, beforeEach, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { nextTick } from "vue";
import AutoComplete from "primevue/autocomplete";
import InputText from "primevue/inputtext";
import Select from "primevue/select";
import type { AiProviderInput, AiProviderSummary } from "@/api/ai";
import AiProviderDialog from "./AiProviderDialog.vue";

const create = vi.fn();
const update = vi.fn();
const models = vi.fn();
const previewModels = vi.fn();
const testProviderDraft = vi.fn();
const testProvider = vi.fn();

vi.mock("../../api/ai", () => ({
  aiApi: {
    create: (...a: unknown[]) => create(...a),
    update: (...a: unknown[]) => update(...a),
    models: (...a: unknown[]) => models(...a),
    previewModels: (...a: unknown[]) => previewModels(...a),
    testProviderDraft: (...a: unknown[]) => testProviderDraft(...a),
    testProvider: (...a: unknown[]) => testProvider(...a),
  },
}));

function provider(over: Partial<AiProviderSummary> = {}): AiProviderSummary {
  return {
    id: "p1",
    kind: "openai",
    name: "OpenAI",
    model: "gpt-4o",
    hasKey: true,
    createdAt: "",
    updatedAt: "",
    ...over,
  };
}

function mountDialog(
  props: Partial<InstanceType<typeof AiProviderDialog>["$props"]> = {},
) {
  return mount(AiProviderDialog, {
    props: {
      visible: true,
      providers: [],
      ...props,
    },
    global: {
      stubs: {
        teleport: true,
      },
    },
  });
}

beforeEach(() => {
  create.mockReset();
  update.mockReset();
  models.mockReset();
  previewModels.mockReset();
  testProviderDraft.mockReset();
  testProvider.mockReset();
  testProviderDraft.mockResolvedValue({ ok: true });
  testProvider.mockResolvedValue({ ok: true });
});

describe("AiProviderDialog", () => {
  it("requires a base URL for OpenAI-compatible providers before saving", async () => {
    const wrapper = mountDialog();
    await flushPromises();
    wrapper
      .findComponent(Select)
      .vm.$emit("update:modelValue", "openai_compatible");
    wrapper.findComponent(AutoComplete).vm.$emit("update:modelValue", "llama3");
    await flushPromises();

    await wrapper.find("[data-testid='save-ai-provider']").trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain("Base URL is required");
    expect(create).not.toHaveBeenCalled();
  });

  it("tests an unsaved provider draft with the current form values", async () => {
    const wrapper = mountDialog();
    await flushPromises();
    wrapper
      .findComponent(Select)
      .vm.$emit("update:modelValue", "openai_compatible");
    await flushPromises();
    wrapper
      .findAllComponents(InputText)[1]
      .vm.$emit("update:modelValue", "http://127.0.0.1:11434/v1");
    wrapper.findComponent(AutoComplete).vm.$emit("update:modelValue", "llama3");
    await flushPromises();

    await wrapper.find("[data-testid='test-ai-provider']").trigger("click");
    await flushPromises();

    expect(testProviderDraft).toHaveBeenCalledWith(
      expect.objectContaining<Partial<AiProviderInput>>({
        kind: "openai_compatible",
        name: "Custom provider",
        baseUrl: "http://127.0.0.1:11434/v1",
        model: "llama3",
      }),
    );
    expect(wrapper.text()).toContain("Connection OK");
  });

  it("shows a footer loading state while testing a provider", async () => {
    let resolveTest!: (value: { ok: boolean }) => void;
    testProviderDraft.mockReturnValueOnce(
      new Promise((resolve) => {
        resolveTest = resolve;
      }),
    );
    const wrapper = mountDialog();
    await flushPromises();
    wrapper
      .findComponent(Select)
      .vm.$emit("update:modelValue", "openai_compatible");
    await flushPromises();
    wrapper
      .findAllComponents(InputText)[1]
      .vm.$emit("update:modelValue", "http://127.0.0.1:11434/v1");
    wrapper.findComponent(AutoComplete).vm.$emit("update:modelValue", "llama3");
    await flushPromises();

    await wrapper.find("[data-testid='test-ai-provider']").trigger("click");
    await nextTick();

    expect(wrapper.text()).toContain("Testing...");
    expect(
      wrapper.find("[data-testid='save-ai-provider']").attributes(),
    ).toHaveProperty("disabled");

    resolveTest({ ok: true });
    await flushPromises();
    expect(wrapper.text()).toContain("Connection OK");
  });

  it("requires an API key before testing a built-in provider draft", async () => {
    const wrapper = mountDialog();
    await flushPromises();
    wrapper
      .findComponent(AutoComplete)
      .vm.$emit("update:modelValue", "z-ai/glm-4.5-air");
    await flushPromises();

    await wrapper.find("[data-testid='test-ai-provider']").trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain("API key is required");
    expect(testProviderDraft).not.toHaveBeenCalled();
  });

  it("requires an API key before creating a built-in provider", async () => {
    const wrapper = mountDialog();
    await flushPromises();
    wrapper
      .findComponent(AutoComplete)
      .vm.$emit("update:modelValue", "z-ai/glm-4.5-air");
    await flushPromises();

    await wrapper.find("[data-testid='save-ai-provider']").trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain("API key is required");
    expect(create).not.toHaveBeenCalled();
  });

  it("shows a footer loading state while saving a provider", async () => {
    let resolveCreate!: (value: AiProviderSummary) => void;
    create.mockReturnValueOnce(
      new Promise((resolve) => {
        resolveCreate = resolve;
      }),
    );
    const wrapper = mountDialog();
    await flushPromises();
    wrapper
      .findComponent(Select)
      .vm.$emit("update:modelValue", "openai_compatible");
    await flushPromises();
    wrapper
      .findAllComponents(InputText)[1]
      .vm.$emit("update:modelValue", "http://127.0.0.1:11434/v1");
    wrapper.findComponent(AutoComplete).vm.$emit("update:modelValue", "llama3");
    await flushPromises();

    await wrapper.find("[data-testid='save-ai-provider']").trigger("click");
    await nextTick();

    expect(wrapper.text()).toContain("Saving...");
    expect(wrapper.text()).toContain("Saving provider...");
    expect(
      wrapper.find("[data-testid='test-ai-provider']").attributes(),
    ).toHaveProperty("disabled");

    resolveCreate(provider({ kind: "openai_compatible", model: "llama3" }));
    await flushPromises();
    expect(wrapper.emitted("saved")).toBeTruthy();
  });

  it("requires an API key when changing a saved provider to a built-in kind", async () => {
    const wrapper = mountDialog({
      provider: provider({
        id: "p-saved",
        kind: "openai_compatible",
        name: "Local",
        baseUrl: "http://127.0.0.1:11434/v1",
        model: "llama3",
      }),
    });
    await flushPromises();
    wrapper.findComponent(Select).vm.$emit("update:modelValue", "openrouter");
    wrapper
      .findComponent(AutoComplete)
      .vm.$emit("update:modelValue", "openai/gpt-4o");
    await flushPromises();

    await wrapper.find("[data-testid='save-ai-provider']").trigger("click");
    await flushPromises();

    expect(wrapper.text()).toContain("API key is required");
    expect(update).not.toHaveBeenCalled();
  });

  it("uses the saved-provider test when editing unchanged connection settings", async () => {
    const wrapper = mountDialog({
      provider: provider({
        id: "p-saved",
        kind: "openai_compatible",
        name: "Local",
        baseUrl: "http://127.0.0.1:11434/v1",
        model: "llama3",
      }),
    });
    await flushPromises();

    await wrapper.find("[data-testid='test-ai-provider']").trigger("click");
    await flushPromises();

    expect(testProvider).toHaveBeenCalledWith("p-saved");
    expect(testProviderDraft).not.toHaveBeenCalled();
  });

  it("uses the draft test when editing changes connection settings", async () => {
    const wrapper = mountDialog({
      provider: provider({
        id: "p-saved",
        kind: "openai_compatible",
        name: "Local",
        baseUrl: "http://127.0.0.1:11434/v1",
        model: "llama3",
      }),
    });
    await flushPromises();
    wrapper
      .findAllComponents(InputText)[1]
      .vm.$emit("update:modelValue", "http://127.0.0.1:11435/v1");
    await flushPromises();

    await wrapper.find("[data-testid='test-ai-provider']").trigger("click");
    await flushPromises();

    expect(testProvider).not.toHaveBeenCalled();
    expect(testProviderDraft).toHaveBeenCalledWith(
      expect.objectContaining({ baseUrl: "http://127.0.0.1:11435/v1" }),
    );
  });
});

describe("AiProviderDialog labels", () => {
  it("names the provider select by its visible label", async () => {
    const w = mountDialog();
    await flushPromises();
    expect(w.get("#ai-provider-kind-label").text()).toBe("Provider");
    const combobox = w.findComponent(Select).get('[role="combobox"]');
    expect(combobox.attributes("aria-labelledby")).toBe(
      "ai-provider-kind-label",
    );
  });
});
